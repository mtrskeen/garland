package io.github.mtrskeen.garland;

import android.annotation.SuppressLint;
import android.content.Context;
import android.net.ConnectivityManager;
import android.net.LinkAddress;
import android.net.LinkProperties;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.net.NetworkRequest;
import android.net.RouteInfo;
import android.net.nsd.NsdManager;
import android.net.nsd.NsdServiceInfo;
import android.net.wifi.WifiInfo;
import android.net.wifi.WifiManager;
import android.net.wifi.WifiNetworkSpecifier;
import android.os.Build;

import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.Inet4Address;
import java.net.InetAddress;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Set;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.concurrent.atomic.AtomicReference;

/**
 * Android networking bridge for WLED controllers:
 * - mDNS discovery (_wled._tcp.) via NsdManager + MulticastLock;
 * - Exposes Android Network.getNetworkHandle() for NDK android_setsocknetwork()
 *   so native Go sockets (HTTP JSON, WebSocket /ws, local diag) route over Wi-Fi /
 *   standalone WLED-AP even when cellular data (LTE/5G) is default, while public
 *   HTTPS updates route over a validated internet network;
 * - Fast pre-probe of already-connected unvalidated Wi-Fi APs without requiring
 *   ACCESS_FINE_LOCATION, plus parallel manual Wi-Fi catch during WifiNetworkSpecifier.
 */
public final class WledNetBridge {
    private static final String SERVICE_TYPE = "_wled._tcp.";

    private final Context ctx;
    private final ConnectivityManager cm;
    private final WifiManager wm;
    private final NsdManager nsd;
    private final ExecutorService resolveExec = Executors.newSingleThreadExecutor();

    private final Object wifiLock = new Object();
    private final Set<Network> trackedWifi = new LinkedHashSet<>();
    private ConnectivityManager.NetworkCallback wifiTrackerCb;

    private final Object apLock = new Object();
    private volatile NativeCore core;
    private volatile WifiManager.MulticastLock multicastLock;
    private volatile NsdManager.DiscoveryListener discoveryListener;
    private volatile ConnectivityManager.NetworkCallback apCallback;
    private volatile ConnectivityManager.NetworkCallback apManualCallback;
    private volatile AtomicBoolean apCancelled;
    private volatile CountDownLatch apLatch;
    private volatile Network apNetwork;
    private volatile String activeApSsid = "";

    public WledNetBridge(Context ctx) {
        this.ctx = ctx.getApplicationContext();
        this.cm = (ConnectivityManager) this.ctx.getSystemService(Context.CONNECTIVITY_SERVICE);
        this.wm = (WifiManager) this.ctx.getSystemService(Context.WIFI_SERVICE);
        this.nsd = (NsdManager) this.ctx.getSystemService(Context.NSD_SERVICE);
        startWifiTracker();
    }

    private void startWifiTracker() {
        if (cm == null) return;
        ConnectivityManager.NetworkCallback cb = new ConnectivityManager.NetworkCallback() {
            @Override
            public void onAvailable(Network network) {
                synchronized (wifiLock) {
                    trackedWifi.add(network);
                }
            }

            @Override
            public void onLost(Network network) {
                synchronized (wifiLock) {
                    trackedWifi.remove(network);
                }
            }
        };
        try {
            NetworkRequest req = new NetworkRequest.Builder()
                .addTransportType(NetworkCapabilities.TRANSPORT_WIFI)
                .removeCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
                .build();
            cm.registerNetworkCallback(req, cb);
            wifiTrackerCb = cb;
        } catch (Exception ignored) {
        }
    }

    public void attachCore(NativeCore core) {
        this.core = core;
    }

    public void notifyCurrentState() {
        NativeCore c = core;
        if (c != null) {
            c.nativeOnLanState(isWifiAvailable() ? "wifi" : "unavailable", "", activeApSsid != null ? activeApSsid : "");
        }
    }

    public String stateJson() {
        try {
            JSONObject o = new JSONObject();
            o.put("network", isWifiAvailable() ? "wifi" : "unavailable");
            o.put("ssid", "");
            o.put("apSsid", activeApSsid != null ? activeApSsid : "");
            return o.toString();
        } catch (Exception e) {
            return "{\"network\":\"wifi\",\"ssid\":\"\",\"apSsid\":\"\"}";
        }
    }

    private boolean isWifiAvailable() {
        if (apNetwork != null) return true;
        return findWifiNetwork(false) != null;
    }

    /**
     * Returns the Android net_handle_t for native Go sockets targeting WLED / local Wi-Fi.
     * When preferAp is true, prioritizes the bound AP network or any unvalidated Wi-Fi AP.
     */
    public long getTargetWifiNetworkHandle(boolean preferAp) {
        Network net = apNetwork;
        if (net == null) {
            net = findWifiNetwork(preferAp);
        }
        if (net == null) {
            return 0L;
        }
        try {
            return net.getNetworkHandle();
        } catch (Exception ignored) {
            return 0L;
        }
    }

    /**
     * Returns the Android net_handle_t of a validated public internet network (e.g. LTE/5G or
     * home Wi-Fi with internet), explicitly excluding any bound offline WLED-AP network so
     * HTTPS scene-pack / app updates work even while connected to a standalone WLED AP.
     */
    @SuppressWarnings("deprecation")
    public long getInternetNetworkHandle() {
        if (cm == null) return 0L;
        Network ap = apNetwork;
        try {
            Network active = cm.getActiveNetwork();
            if (active != null && !active.equals(ap)) {
                NetworkCapabilities caps = cm.getNetworkCapabilities(active);
                if (caps != null
                    && caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
                    && caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED)) {
                    return active.getNetworkHandle();
                }
            }
            for (Network net : cm.getAllNetworks()) {
                if (net == null || net.equals(ap)) continue;
                NetworkCapabilities caps = cm.getNetworkCapabilities(net);
                if (caps != null
                    && caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
                    && caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED)) {
                    return net.getNetworkHandle();
                }
            }
        } catch (Exception ignored) {
        }
        return 0L;
    }

    public String startMdns() {
        if (nsd == null) {
            return "ERROR:LAN_UNAVAILABLE:NsdManager unavailable";
        }
        stopMdns();

        if (wm != null) {
            try {
                WifiManager.MulticastLock lock = wm.createMulticastLock("garland-wled-mdns");
                lock.setReferenceCounted(false);
                lock.acquire();
                multicastLock = lock;
            } catch (Exception ignored) {
            }
        }

        NsdManager.DiscoveryListener listener = new NsdManager.DiscoveryListener() {
            @Override
            public void onDiscoveryStarted(String regType) {}

            @Override
            public void onServiceFound(NsdServiceInfo serviceInfo) {
                resolveExec.execute(() -> resolveOne(serviceInfo));
            }

            @Override
            public void onServiceLost(NsdServiceInfo serviceInfo) {}

            @Override
            public void onDiscoveryStopped(String serviceType) {}

            @Override
            public void onStartDiscoveryFailed(String serviceType, int errorCode) {
                stopMdns();
            }

            @Override
            public void onStopDiscoveryFailed(String serviceType, int errorCode) {}
        };
        discoveryListener = listener;
        try {
            nsd.discoverServices(SERVICE_TYPE, NsdManager.PROTOCOL_DNS_SD, listener);
            return "";
        } catch (Exception e) {
            discoveryListener = null;
            return "ERROR:LAN_UNAVAILABLE:" + e.getMessage();
        }
    }

    @SuppressWarnings("deprecation")
    private void resolveOne(NsdServiceInfo info) {
        if (nsd == null || info == null) return;
        CountDownLatch latch = new CountDownLatch(1);
        try {
            nsd.resolveService(info, new NsdManager.ResolveListener() {
                @Override
                public void onResolveFailed(NsdServiceInfo si, int errorCode) {
                    latch.countDown();
                }

                @Override
                public void onServiceResolved(NsdServiceInfo si) {
                    NativeCore c = core;
                    InetAddress host = si.getHost();
                    if (c != null && host != null && host.getHostAddress() != null) {
                        String name = si.getServiceName() != null ? si.getServiceName() : "WLED";
                        String ip = host.getHostAddress();
                        String hostName = name + ".local";
                        c.nativeOnMdnsFound(name, hostName, ip, si.getPort());
                    }
                    latch.countDown();
                }
            });
            latch.await(3000, TimeUnit.MILLISECONDS);
        } catch (Exception ignored) {
        }
    }

    public void stopMdns() {
        NsdManager.DiscoveryListener l = discoveryListener;
        discoveryListener = null;
        if (l != null && nsd != null) {
            try {
                nsd.stopServiceDiscovery(l);
            } catch (Exception ignored) {
            }
        }
        WifiManager.MulticastLock lock = multicastLock;
        multicastLock = null;
        if (lock != null) {
            try {
                if (lock.isHeld()) lock.release();
            } catch (Exception ignored) {
            }
        }
    }

    /**
     * Extracts deduplicated IPv4 gateway candidates from LinkProperties routes and link
     * addresses (plus 4.3.2.1 and 192.168.4.1 fallbacks) as a comma-separated list.
     */
    private String extractGatewayCandidates(Network net) {
        Set<String> cands = new LinkedHashSet<>();
        if (cm != null && net != null) {
            try {
                LinkProperties lp = cm.getLinkProperties(net);
                if (lp != null) {
                    for (RouteInfo r : lp.getRoutes()) {
                        InetAddress gw = r.getGateway();
                        if (gw instanceof Inet4Address && !gw.isAnyLocalAddress() && !gw.isLoopbackAddress()) {
                            String ip = gw.getHostAddress();
                            if (ip != null && !ip.isEmpty()) cands.add(ip);
                        }
                    }
                    for (LinkAddress la : lp.getLinkAddresses()) {
                        InetAddress addr = la.getAddress();
                        if (addr instanceof Inet4Address && !addr.isLoopbackAddress()) {
                            byte[] b = addr.getAddress();
                            if (b != null && b.length == 4) {
                                cands.add((b[0] & 0xFF) + "." + (b[1] & 0xFF) + "." + (b[2] & 0xFF) + ".1");
                            }
                        }
                    }
                }
            } catch (Exception ignored) {
            }
        }
        cands.add("4.3.2.1");
        cands.add("192.168.4.1");
        return joinCsv(cands);
    }

    private static String joinCsv(Set<String> items) {
        StringBuilder sb = new StringBuilder();
        for (String c : items) {
            if (c == null || c.isEmpty()) continue;
            if (sb.length() > 0) sb.append(',');
            sb.append(c);
        }
        return sb.toString();
    }

    private static String prependCandidate(String firstIp, String csv) {
        Set<String> ordered = new LinkedHashSet<>();
        if (firstIp != null && !firstIp.isEmpty()) ordered.add(firstIp);
        if (csv != null) {
            for (String p : csv.split(",")) {
                String t = p.trim();
                if (!t.isEmpty()) ordered.add(t);
            }
        }
        return joinCsv(ordered);
    }

    @SuppressLint("MissingPermission")
    @SuppressWarnings("deprecation")
    private boolean isAlreadyOnSsid(String wantSsid) {
        if (wm == null || wantSsid == null || wantSsid.isEmpty()) return false;
        try {
            WifiInfo wi = wm.getConnectionInfo();
            if (wi == null || wi.getSSID() == null) return false;
            String cur = wi.getSSID().trim();
            if (cur.startsWith("\"") && cur.endsWith("\"") && cur.length() >= 2) {
                cur = cur.substring(1, cur.length() - 1);
            }
            if (cur.equals("<unknown ssid>") || cur.isEmpty()) return false;
            return cur.equals(wantSsid);
        } catch (Exception ignored) {
            return false;
        }
    }

    private boolean hasIpv4Link(Network net) {
        if (cm == null || net == null) return false;
        try {
            LinkProperties lp = cm.getLinkProperties(net);
            if (lp == null) return false;
            for (LinkAddress la : lp.getLinkAddresses()) {
                InetAddress addr = la.getAddress();
                if (addr instanceof Inet4Address && !addr.isLoopbackAddress()) {
                    return true;
                }
            }
            for (RouteInfo r : lp.getRoutes()) {
                InetAddress gw = r.getGateway();
                if (gw instanceof Inet4Address && !gw.isAnyLocalAddress() && !gw.isLoopbackAddress()) {
                    return true;
                }
            }
        } catch (Exception ignored) {
        }
        return false;
    }

    private void waitForIpv4LinkProperties(Network net, long maxWaitMs) {
        long deadline = System.currentTimeMillis() + maxWaitMs;
        while (!hasIpv4Link(net) && System.currentTimeMillis() < deadline) {
            try {
                Thread.sleep(120);
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
                return;
            }
        }
    }

    @SuppressWarnings("deprecation")
    private List<Network> collectWifiNetworks() {
        Set<Network> nets = new LinkedHashSet<>();
        if (cm == null) return new ArrayList<>();
        try {
            Network active = cm.getActiveNetwork();
            if (active != null) {
                NetworkCapabilities caps = cm.getNetworkCapabilities(active);
                if (caps != null && caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)) {
                    nets.add(active);
                }
            }
        } catch (Exception ignored) {
        }
        synchronized (wifiLock) {
            for (Network n : trackedWifi) {
                try {
                    NetworkCapabilities caps = cm.getNetworkCapabilities(n);
                    if (caps != null && caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)) {
                        nets.add(n);
                    }
                } catch (Exception ignored) {
                }
            }
        }
        try {
            for (Network n : cm.getAllNetworks()) {
                if (n == null) continue;
                NetworkCapabilities caps = cm.getNetworkCapabilities(n);
                if (caps != null && caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)) {
                    nets.add(n);
                }
            }
        } catch (Exception ignored) {
        }
        return new ArrayList<>(nets);
    }

    private boolean isOfflineOrUnvalidatedWifi(Network net) {
        if (cm == null || net == null) return false;
        try {
            NetworkCapabilities caps = cm.getNetworkCapabilities(net);
            if (caps == null || !caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)) {
                return false;
            }
            return !caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED)
                || !caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET);
        } catch (Exception ignored) {
            return false;
        }
    }

    /**
     * Finds a connected Wi-Fi network even when cellular data is the system default
     * active network (common on Android when manually joined to an offline WLED-AP).
     */
    private Network findWifiNetwork(boolean preferUnvalidated) {
        List<Network> all = collectWifiNetworks();
        if (all.isEmpty()) return null;
        if (preferUnvalidated) {
            for (Network n : all) {
                if (isOfflineOrUnvalidatedWifi(n)) return n;
            }
            return all.get(0);
        }
        // Prefer validated home/LAN Wi-Fi when preferUnvalidated is false, else any Wi-Fi.
        for (Network n : all) {
            if (!isOfflineOrUnvalidatedWifi(n)) return n;
        }
        return all.get(0);
    }

    /**
     * Lists already-connected Wi-Fi networks that could be a standalone controller AP:
     * either matching cleanSsid (when visible) or lacking NET_CAPABILITY_VALIDATED /
     * NET_CAPABILITY_INTERNET.
     */
    private List<Network> findCandidateApWifiNetworks(String cleanSsid) {
        boolean ssidMatches = isAlreadyOnSsid(cleanSsid);
        List<Network> out = new ArrayList<>();
        for (Network net : collectWifiNetworks()) {
            if (ssidMatches || isOfflineOrUnvalidatedWifi(net)) {
                out.add(net);
            }
        }
        return out;
    }

    /**
     * Quickly probes WLED /json over a specific Android Network (up to 1.5 s total across
     * gateway candidates in parallel) via Network.openConnection() without changing
     * process-wide bindings. Returns the responding IPv4 or null if not WLED.
     */
    private String probeWledOnNetwork(Network net, String candidatesCsv) {
        if (net == null || candidatesCsv == null || candidatesCsv.isEmpty()) return null;
        List<String> ips = new ArrayList<>();
        for (String p : candidatesCsv.split(",")) {
            String t = p.trim();
            if (!t.isEmpty() && !ips.contains(t)) {
                ips.add(t);
                if (ips.size() >= 4) break;
            }
        }
        if (ips.isEmpty()) return null;

        ExecutorService pool = Executors.newFixedThreadPool(ips.size());
        CountDownLatch done = new CountDownLatch(1);
        CountDownLatch allDone = new CountDownLatch(ips.size());
        AtomicReference<String> matched = new AtomicReference<>(null);
        try {
            for (String ip : ips) {
                pool.execute(() -> {
                    HttpURLConnection conn = null;
                    try {
                        URL url = new URL("http://" + ip + "/json");
                        conn = (HttpURLConnection) net.openConnection(url);
                        conn.setRequestMethod("GET");
                        conn.setConnectTimeout(1500);
                        conn.setReadTimeout(1500);
                        conn.setInstanceFollowRedirects(false);
                        conn.setUseCaches(false);
                        if (conn.getResponseCode() == 200) {
                            try (InputStream in = conn.getInputStream()) {
                                ByteArrayOutputStream buf = new ByteArrayOutputStream();
                                byte[] tmp = new byte[1024];
                                int n;
                                int total = 0;
                                while ((n = in.read(tmp)) > 0 && total < 4096) {
                                    buf.write(tmp, 0, n);
                                    total += n;
                                }
                                String body = new String(buf.toByteArray(), StandardCharsets.UTF_8);
                                if (body.contains("\"info\"") || body.contains("\"state\"")) {
                                    if (matched.compareAndSet(null, ip)) {
                                        done.countDown();
                                    }
                                }
                            }
                        }
                    } catch (Exception ignored) {
                    } finally {
                        if (conn != null) {
                            try { conn.disconnect(); } catch (Exception ignored) {}
                        }
                        allDone.countDown();
                        if (allDone.getCount() == 0) {
                            done.countDown();
                        }
                    }
                });
            }
            done.await(1650, TimeUnit.MILLISECONDS);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
        } finally {
            pool.shutdownNow();
        }
        return matched.get();
    }

    private String bindExistingWifiForAp(Network wifiNet, String cleanSsid, String preferredIp) {
        disconnectAp();
        ConnectivityManager.NetworkCallback watchCb = new ConnectivityManager.NetworkCallback() {
            @Override
            public void onLost(Network network) {
                handleApNetworkLost(network, this);
            }
        };
        NetworkRequest watchReq = new NetworkRequest.Builder()
            .addTransportType(NetworkCapabilities.TRANSPORT_WIFI)
            .removeCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
            .build();
        synchronized (apLock) {
            apNetwork = wifiNet;
            activeApSsid = cleanSsid;
            apCallback = watchCb;
            if (cm != null) {
                try {
                    cm.registerNetworkCallback(watchReq, watchCb);
                } catch (Exception ignored) {
                    apCallback = null;
                }
                try {
                    cm.bindProcessToNetwork(wifiNet);
                } catch (Exception ignored) {
                }
            }
        }
        String candidates = prependCandidate(preferredIp, extractGatewayCandidates(wifiNet));
        NativeCore c = core;
        if (c != null) {
            c.nativeOnLanState("wifi", "", cleanSsid);
        }
        return candidates;
    }

    private void handleApNetworkLost(Network network, ConnectivityManager.NetworkCallback ownerCb) {
        ConnectivityManager.NetworkCallback toUnregister1 = null;
        ConnectivityManager.NetworkCallback toUnregister2 = null;
        boolean lostActive = false;
        synchronized (apLock) {
            if (network != null && network.equals(apNetwork)) {
                try { if (cm != null) cm.bindProcessToNetwork(null); } catch (Exception ignored) {}
                apNetwork = null;
                activeApSsid = "";
                toUnregister1 = apCallback;
                apCallback = null;
                toUnregister2 = apManualCallback;
                apManualCallback = null;
                lostActive = true;
            }
        }
        if (toUnregister1 != null && cm != null) {
            try { cm.unregisterNetworkCallback(toUnregister1); } catch (Exception ignored) {}
        }
        if (toUnregister2 != null && toUnregister2 != toUnregister1 && cm != null) {
            try { cm.unregisterNetworkCallback(toUnregister2); } catch (Exception ignored) {}
        }
        if (lostActive) {
            NativeCore c = core;
            if (c != null) {
                c.nativeOnLanState(isWifiAvailable() ? "wifi" : "unavailable", "", "");
            }
        }
    }

    public String connectAp(String ssid, String passphrase) {
        if (cm == null) {
            return "ERROR:WLED_AP_CONNECT_FAILED:ConnectivityManager unavailable";
        }
        String cleanSsid = ssid != null && !ssid.trim().isEmpty() ? ssid.trim() : "WLED-AP";

        // 1. Fast pre-probe BEFORE WifiNetworkSpecifier:
        // If phone is already on this exact SSID (when visible) OR on an unvalidated Wi-Fi AP
        // where WLED answers /json on its gateway within 1.5 s, bind immediately with zero dialog!
        List<Network> existingCands = findCandidateApWifiNetworks(cleanSsid);
        Set<Network> preExistingNonWled = new HashSet<>();
        boolean exactSsidMatch = isAlreadyOnSsid(cleanSsid);
        for (Network candNet : existingCands) {
            if (exactSsidMatch) {
                return bindExistingWifiForAp(candNet, cleanSsid, null);
            }
            String csv = extractGatewayCandidates(candNet);
            String hitIp = probeWledOnNetwork(candNet, csv);
            if (hitIp != null) {
                return bindExistingWifiForAp(candNet, cleanSsid, hitIp);
            }
            preExistingNonWled.add(candNet);
        }

        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
            if (!existingCands.isEmpty()) {
                return bindExistingWifiForAp(existingCands.get(0), cleanSsid, null);
            }
            return "ERROR:WLED_AP_CONNECT_FAILED:WifiNetworkSpecifier requires Android 10+";
        }
        disconnectAp();

        WifiNetworkSpecifier.Builder specBuilder = new WifiNetworkSpecifier.Builder().setSsid(cleanSsid);
        if (passphrase != null && !passphrase.isEmpty()) {
            specBuilder.setWpa2Passphrase(passphrase);
        }

        NetworkRequest specReq = new NetworkRequest.Builder()
            .addTransportType(NetworkCapabilities.TRANSPORT_WIFI)
            .removeCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
            .setNetworkSpecifier(specBuilder.build())
            .build();

        NetworkRequest manualReq = new NetworkRequest.Builder()
            .addTransportType(NetworkCapabilities.TRANSPORT_WIFI)
            .removeCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
            .build();

        CountDownLatch latch = new CountDownLatch(1);
        AtomicBoolean cancelled = new AtomicBoolean(false);
        final Network[] bound = new Network[1];
        final boolean[] boundViaManual = new boolean[1];
        final String[] manualHitIp = new String[1];
        final boolean[] unavailable = new boolean[1];
        final Set<Network> probingManual = new HashSet<>();
        final ExecutorService manualProbeExec = Executors.newCachedThreadPool();

        ConnectivityManager.NetworkCallback specCb = new ConnectivityManager.NetworkCallback() {
            @Override
            public void onAvailable(Network network) {
                boolean reject = false;
                synchronized (apLock) {
                    if (cancelled.get() || apCallback != this) {
                        reject = true;
                    } else if (bound[0] != null) {
                        // If manualWatchCb already adopted this exact specifier-created Network,
                        // keep specCb registered so Android 10-15 does not tear down the AP link!
                        if (!network.equals(bound[0])) {
                            reject = true;
                            apCallback = null;
                        }
                    } else {
                        bound[0] = network;
                        boundViaManual[0] = false;
                        apNetwork = network;
                        activeApSsid = cleanSsid;
                        try { cm.bindProcessToNetwork(network); } catch (Exception ignored) {}
                    }
                }
                if (reject) {
                    try { cm.unregisterNetworkCallback(this); } catch (Exception ignored) {}
                }
                latch.countDown();
            }

            @Override
            public void onUnavailable() {
                synchronized (apLock) {
                    if (bound[0] == null) {
                        unavailable[0] = true;
                        latch.countDown();
                    }
                }
            }

            @Override
            public void onLost(Network network) {
                handleApNetworkLost(network, this);
            }
        };

        // Parallel watcher: if the user switches Wi-Fi manually in Android settings/quick-panel
        // to the WLED AP while WifiNetworkSpecifier is waiting, confirm live WLED /json on an
        // executor thread before adopting (never hijacking unrelated unvalidated Wi-Fi networks
        // and never unregistering specCb while active).
        ConnectivityManager.NetworkCallback manualWatchCb = new ConnectivityManager.NetworkCallback() {
            private void maybeAdopt(Network net) {
                if (net == null || cancelled.get()) return;
                synchronized (apLock) {
                    if (bound[0] != null || cancelled.get() || apManualCallback != this) return;
                }
                if (preExistingNonWled.contains(net) && !isAlreadyOnSsid(cleanSsid)) {
                    return;
                }
                if (!isOfflineOrUnvalidatedWifi(net) && !isAlreadyOnSsid(cleanSsid)) {
                    return;
                }
                if (!hasIpv4Link(net)) {
                    return;
                }
                synchronized (apLock) {
                    if (bound[0] != null || cancelled.get() || apManualCallback != this) return;
                    if (!probingManual.add(net)) return;
                }
                final ConnectivityManager.NetworkCallback self = this;
                try {
                    manualProbeExec.execute(() -> {
                        try {
                            if (cancelled.get()) return;
                            String csv = extractGatewayCandidates(net);
                            String hitIp = probeWledOnNetwork(net, csv);
                            if (hitIp == null) {
                                return;
                            }
                            synchronized (apLock) {
                                if (cancelled.get() || bound[0] != null || apManualCallback != self) return;
                                bound[0] = net;
                                boundViaManual[0] = true;
                                manualHitIp[0] = hitIp;
                                apNetwork = net;
                                activeApSsid = cleanSsid;
                                try { cm.bindProcessToNetwork(net); } catch (Exception ignored) {}
                            }
                            latch.countDown();
                        } finally {
                            synchronized (apLock) {
                                probingManual.remove(net);
                            }
                        }
                    });
                } catch (Exception ignored) {
                    synchronized (apLock) {
                        probingManual.remove(net);
                    }
                }
            }

            @Override
            public void onAvailable(Network network) {
                maybeAdopt(network);
            }

            @Override
            public void onCapabilitiesChanged(Network network, NetworkCapabilities caps) {
                maybeAdopt(network);
            }

            @Override
            public void onLinkPropertiesChanged(Network network, LinkProperties lp) {
                maybeAdopt(network);
            }

            @Override
            public void onLost(Network network) {
                handleApNetworkLost(network, this);
            }
        };

        synchronized (apLock) {
            apCancelled = cancelled;
            apLatch = latch;
            apCallback = specCb;
            apManualCallback = manualWatchCb;
        }
        try {
            cm.registerNetworkCallback(manualReq, manualWatchCb);
        } catch (Exception ignored) {
            synchronized (apLock) {
                if (apManualCallback == manualWatchCb) apManualCallback = null;
            }
        }
        try {
            cm.requestNetwork(specReq, specCb, 20000);
        } catch (Exception e) {
            cancelled.set(true);
            manualProbeExec.shutdownNow();
            disconnectAp();
            // Last-chance check for a manually joined AP.
            for (Network candNet : findCandidateApWifiNetworks(cleanSsid)) {
                String hitIp = probeWledOnNetwork(candNet, extractGatewayCandidates(candNet));
                if (hitIp != null) {
                    return bindExistingWifiForAp(candNet, cleanSsid, hitIp);
                }
            }
            return "ERROR:WLED_AP_CONNECT_FAILED:" + e.getMessage();
        }

        try {
            latch.await(21, TimeUnit.SECONDS);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            cancelled.set(true);
            manualProbeExec.shutdownNow();
            disconnectAp();
            return "ERROR:WLED_AP_CONNECT_FAILED:Interrupted";
        } finally {
            manualProbeExec.shutdownNow();
        }

        boolean ok;
        boolean viaManual;
        Network joinedNet;
        String confirmedIp;
        ConnectivityManager.NetworkCallback toUnregister = null;
        synchronized (apLock) {
            ok = !cancelled.get() && bound[0] != null && apNetwork != null;
            viaManual = boundViaManual[0];
            joinedNet = bound[0];
            confirmedIp = manualHitIp[0];
            if (ok) {
                if (!viaManual) {
                    // Joined directly via WifiNetworkSpecifier: drop the passive manual watcher,
                    // keep specCb alive in apCallback for the entire AP session.
                    toUnregister = manualWatchCb;
                    apManualCallback = null;
                }
                // When viaManual is true, intentionally keep BOTH specCb and manualWatchCb
                // registered until disconnectAp()/onLost() so Android never tears down a
                // WifiNetworkSpecifier-managed network if manualWatchCb fired first.
            } else {
                cancelled.set(true);
            }
        }
        if (toUnregister != null) {
            try { cm.unregisterNetworkCallback(toUnregister); } catch (Exception ignored) {}
        }

        if (!ok) {
            disconnectAp();
            // Final check in case the user manually joined an unvalidated WLED-AP just as specifier timed out.
            for (Network candNet : findCandidateApWifiNetworks(cleanSsid)) {
                if (!preExistingNonWled.contains(candNet) || isAlreadyOnSsid(cleanSsid)) {
                    String csv = extractGatewayCandidates(candNet);
                    String hitIp = probeWledOnNetwork(candNet, csv);
                    if (hitIp != null || isAlreadyOnSsid(cleanSsid)) {
                        return bindExistingWifiForAp(candNet, cleanSsid, hitIp);
                    }
                }
            }
            return "ERROR:WLED_AP_CONNECT_FAILED:Could not join " + cleanSsid;
        }

        waitForIpv4LinkProperties(joinedNet, 1500);
        String candidates = prependCandidate(confirmedIp, extractGatewayCandidates(joinedNet));
        NativeCore c = core;
        if (c != null) {
            c.nativeOnLanState("wifi", "", cleanSsid);
        }
        return candidates;
    }

    public void disconnectAp() {
        ConnectivityManager.NetworkCallback cb1;
        ConnectivityManager.NetworkCallback cb2;
        CountDownLatch l;
        synchronized (apLock) {
            AtomicBoolean canc = apCancelled;
            if (canc != null) {
                canc.set(true);
            }
            l = apLatch;
            apLatch = null;
            cb1 = apCallback;
            apCallback = null;
            cb2 = apManualCallback;
            apManualCallback = null;
            apNetwork = null;
            activeApSsid = "";
            if (cm != null) {
                try {
                    cm.bindProcessToNetwork(null);
                } catch (Exception ignored) {
                }
            }
        }
        if (l != null) {
            l.countDown();
        }
        if (cm != null && cb1 != null) {
            try {
                cm.unregisterNetworkCallback(cb1);
            } catch (Exception ignored) {
            }
        }
        if (cm != null && cb2 != null && cb2 != cb1) {
            try {
                cm.unregisterNetworkCallback(cb2);
            } catch (Exception ignored) {
            }
        }
    }

    public void shutdown() {
        stopMdns();
        disconnectAp();
        ConnectivityManager.NetworkCallback tracker = wifiTrackerCb;
        wifiTrackerCb = null;
        if (cm != null && tracker != null) {
            try {
                cm.unregisterNetworkCallback(tracker);
            } catch (Exception ignored) {
            }
        }
        resolveExec.shutdownNow();
    }
}
