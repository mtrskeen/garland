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

import java.net.Inet4Address;
import java.net.InetAddress;
import java.util.LinkedHashSet;
import java.util.Set;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicBoolean;

/**
 * Android networking bridge for WLED controllers:
 * - mDNS discovery (_wled._tcp.) via NsdManager + MulticastLock;
 * - 1-tap standalone WLED-AP binding via WifiNetworkSpecifier without
 *   NET_CAPABILITY_INTERNET + dynamic IPv4 gateway extraction (supporting
 *   both 4.3.2.1 and custom AP subnets like 192.168.4.1) and active Wi-Fi fallback.
 */
public final class WledNetBridge {
    private static final String SERVICE_TYPE = "_wled._tcp.";

    private final Context ctx;
    private final ConnectivityManager cm;
    private final WifiManager wm;
    private final NsdManager nsd;
    private final ExecutorService resolveExec = Executors.newSingleThreadExecutor();

    private final Object apLock = new Object();
    private volatile NativeCore core;
    private volatile WifiManager.MulticastLock multicastLock;
    private volatile NsdManager.DiscoveryListener discoveryListener;
    private volatile ConnectivityManager.NetworkCallback apCallback;
    private volatile AtomicBoolean apCancelled;
    private volatile CountDownLatch apLatch;
    private volatile Network apNetwork;
    private volatile String activeApSsid = "";

    public WledNetBridge(Context ctx) {
        this.ctx = ctx.getApplicationContext();
        this.cm = (ConnectivityManager) this.ctx.getSystemService(Context.CONNECTIVITY_SERVICE);
        this.wm = (WifiManager) this.ctx.getSystemService(Context.WIFI_SERVICE);
        this.nsd = (NsdManager) this.ctx.getSystemService(Context.NSD_SERVICE);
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
        return findWifiNetwork() != null;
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
        StringBuilder sb = new StringBuilder();
        for (String c : cands) {
            if (sb.length() > 0) sb.append(',');
            sb.append(c);
        }
        return sb.toString();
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
                Thread.sleep(150);
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
                return;
            }
        }
    }

    /**
     * Finds a connected Wi-Fi network even when cellular data is the system default
     * active network (common on Android when manually joined to an offline WLED-AP).
     */
    @SuppressWarnings("deprecation")
    private Network findWifiNetwork() {
        if (cm == null) return null;
        try {
            Network active = cm.getActiveNetwork();
            if (active != null) {
                NetworkCapabilities caps = cm.getNetworkCapabilities(active);
                if (caps != null && caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)) {
                    return active;
                }
            }
            Network firstWifi = null;
            for (Network net : cm.getAllNetworks()) {
                if (net == null) continue;
                NetworkCapabilities caps = cm.getNetworkCapabilities(net);
                if (caps != null && caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)) {
                    // Prefer an offline (unvalidated) Wi-Fi network — typical for WLED-AP.
                    if (!caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED)) {
                        return net;
                    }
                    if (firstWifi == null) {
                        firstWifi = net;
                    }
                }
            }
            return firstWifi;
        } catch (Exception ignored) {
            return null;
        }
    }

    /**
     * Returns an already-connected Wi-Fi network ONLY if it is safely identified as the
     * requested controller AP: either its SSID matches cleanSsid or it has no
     * NET_CAPABILITY_INTERNET (autonomous controller AP). Never falls back to a home router.
     */
    @SuppressWarnings("deprecation")
    private Network findExistingApWifiNetwork(String cleanSsid) {
        if (cm == null) return null;
        boolean ssidMatches = isAlreadyOnSsid(cleanSsid);
        try {
            Network active = cm.getActiveNetwork();
            if (active != null) {
                NetworkCapabilities caps = cm.getNetworkCapabilities(active);
                if (caps != null && caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)) {
                    if (ssidMatches || !caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)) {
                        return active;
                    }
                }
            }
            for (Network net : cm.getAllNetworks()) {
                if (net == null) continue;
                NetworkCapabilities caps = cm.getNetworkCapabilities(net);
                if (caps != null && caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)) {
                    if (!caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)) {
                        return net;
                    }
                    if (ssidMatches) {
                        return net;
                    }
                }
            }
        } catch (Exception ignored) {
        }
        return null;
    }

    private String bindExistingWifiForAp(Network wifiNet, String cleanSsid) {
        disconnectAp();
        ConnectivityManager.NetworkCallback watchCb = new ConnectivityManager.NetworkCallback() {
            @Override
            public void onLost(Network network) {
                ConnectivityManager.NetworkCallback toUnregister = null;
                boolean lostActive = false;
                synchronized (apLock) {
                    if (network.equals(apNetwork)) {
                        try { cm.bindProcessToNetwork(null); } catch (Exception ignored) {}
                        apNetwork = null;
                        activeApSsid = "";
                        if (apCallback == this) {
                            toUnregister = this;
                            apCallback = null;
                        }
                        lostActive = true;
                    }
                }
                if (toUnregister != null) {
                    try { cm.unregisterNetworkCallback(toUnregister); } catch (Exception ignored) {}
                }
                if (lostActive) {
                    NativeCore c = core;
                    if (c != null) {
                        c.nativeOnLanState(isWifiAvailable() ? "wifi" : "unavailable", "", "");
                    }
                }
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
        String candidates = extractGatewayCandidates(wifiNet);
        NativeCore c = core;
        if (c != null) {
            c.nativeOnLanState("wifi", "", cleanSsid);
        }
        return candidates;
    }

    public String connectAp(String ssid, String passphrase) {
        if (cm == null) {
            return "ERROR:WLED_AP_CONNECT_FAILED:ConnectivityManager unavailable";
        }
        String cleanSsid = ssid != null && !ssid.trim().isEmpty() ? ssid.trim() : "WLED-AP";

        // Fast path: phone is already connected to this exact Wi-Fi AP via system Wi-Fi.
        Network existingApWifi = findExistingApWifiNetwork(cleanSsid);
        if (existingApWifi != null && isAlreadyOnSsid(cleanSsid)) {
            return bindExistingWifiForAp(existingApWifi, cleanSsid);
        }

        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
            if (existingApWifi != null) {
                return bindExistingWifiForAp(existingApWifi, cleanSsid);
            }
            return "ERROR:WLED_AP_CONNECT_FAILED:WifiNetworkSpecifier requires Android 10+";
        }
        disconnectAp();

        WifiNetworkSpecifier.Builder specBuilder = new WifiNetworkSpecifier.Builder().setSsid(cleanSsid);
        if (passphrase != null && !passphrase.isEmpty()) {
            specBuilder.setWpa2Passphrase(passphrase);
        }

        NetworkRequest req = new NetworkRequest.Builder()
            .addTransportType(NetworkCapabilities.TRANSPORT_WIFI)
            .removeCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
            .setNetworkSpecifier(specBuilder.build())
            .build();

        CountDownLatch latch = new CountDownLatch(1);
        AtomicBoolean cancelled = new AtomicBoolean(false);
        final Network[] bound = new Network[1];
        final boolean[] unavailable = new boolean[1];

        ConnectivityManager.NetworkCallback cb = new ConnectivityManager.NetworkCallback() {
            @Override
            public void onAvailable(Network network) {
                boolean reject = false;
                synchronized (apLock) {
                    if (cancelled.get() || apCallback != this) {
                        reject = true;
                    } else {
                        bound[0] = network;
                        apNetwork = network;
                        activeApSsid = cleanSsid;
                        cm.bindProcessToNetwork(network);
                    }
                }
                if (reject) {
                    try { cm.unregisterNetworkCallback(this); } catch (Exception ignored) {}
                }
                latch.countDown();
            }

            @Override
            public void onUnavailable() {
                unavailable[0] = true;
                latch.countDown();
            }

            @Override
            public void onLost(Network network) {
                boolean lostActive = false;
                synchronized (apLock) {
                    if (network.equals(apNetwork)) {
                        cm.bindProcessToNetwork(null);
                        apNetwork = null;
                        activeApSsid = "";
                        lostActive = true;
                    }
                }
                if (lostActive) {
                    NativeCore c = core;
                    if (c != null) {
                        c.nativeOnLanState(isWifiAvailable() ? "wifi" : "unavailable", "", "");
                    }
                }
            }
        };

        synchronized (apLock) {
            apCancelled = cancelled;
            apLatch = latch;
            apCallback = cb;
        }
        try {
            // Allow enough time for the Android system Wi-Fi specifier picker sheet (28s < 35s RPC).
            cm.requestNetwork(req, cb, 28000);
        } catch (Exception e) {
            synchronized (apLock) {
                cancelled.set(true);
                if (apCallback == cb) apCallback = null;
                if (apLatch == latch) apLatch = null;
            }
            Network fallbackAp = findExistingApWifiNetwork(cleanSsid);
            if (fallbackAp != null) {
                return bindExistingWifiForAp(fallbackAp, cleanSsid);
            }
            return "ERROR:WLED_AP_CONNECT_FAILED:" + e.getMessage();
        }

        try {
            latch.await(29, TimeUnit.SECONDS);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            cancelled.set(true);
            disconnectAp();
            return "ERROR:WLED_AP_CONNECT_FAILED:Interrupted";
        }

        boolean ok;
        Network joinedNet;
        synchronized (apLock) {
            ok = !cancelled.get() && !unavailable[0] && bound[0] != null && apNetwork != null;
            joinedNet = bound[0];
            if (!ok) {
                cancelled.set(true);
            }
        }
        if (!ok) {
            disconnectAp();
            // Fallback ONLY if the phone is already on an autonomous offline AP (no NET_CAPABILITY_INTERNET)
            // or exact matching SSID — never fall back to a home router with internet.
            Network fallbackAp = findExistingApWifiNetwork(cleanSsid);
            if (fallbackAp != null) {
                return bindExistingWifiForAp(fallbackAp, cleanSsid);
            }
            return "ERROR:WLED_AP_CONNECT_FAILED:Could not join " + cleanSsid;
        }

        waitForIpv4LinkProperties(joinedNet, 1500);
        String candidates = extractGatewayCandidates(joinedNet);
        NativeCore c = core;
        if (c != null) {
            c.nativeOnLanState("wifi", "", cleanSsid);
        }
        return candidates;
    }

    public void disconnectAp() {
        ConnectivityManager.NetworkCallback cb;
        CountDownLatch l;
        synchronized (apLock) {
            AtomicBoolean canc = apCancelled;
            if (canc != null) {
                canc.set(true);
            }
            l = apLatch;
            apLatch = null;
            cb = apCallback;
            apCallback = null;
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
        if (cm != null && cb != null) {
            try {
                cm.unregisterNetworkCallback(cb);
            } catch (Exception ignored) {
            }
        }
    }

    public void shutdown() {
        stopMdns();
        disconnectAp();
        resolveExec.shutdownNow();
    }
}
