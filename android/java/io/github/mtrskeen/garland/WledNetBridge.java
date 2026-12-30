package io.github.mtrskeen.garland;

import android.content.Context;
import android.net.ConnectivityManager;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.net.NetworkRequest;
import android.net.nsd.NsdManager;
import android.net.nsd.NsdServiceInfo;
import android.net.wifi.WifiManager;
import android.net.wifi.WifiNetworkSpecifier;
import android.os.Build;

import org.json.JSONObject;

import java.net.InetAddress;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicBoolean;

/**
 * Android networking bridge for WLED controllers:
 * - mDNS discovery (_wled._tcp.) via NsdManager + MulticastLock;
 * - 1-tap standalone WLED-AP (4.3.2.1) binding via WifiNetworkSpecifier
 *   without NET_CAPABILITY_INTERNET + ConnectivityManager.bindProcessToNetwork
 *   so traffic to 4.3.2.1 routes cleanly to the garland without dropping LTE/BLE.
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
        if (cm == null) return false;
        Network active = cm.getActiveNetwork();
        if (active == null) return false;
        NetworkCapabilities caps = cm.getNetworkCapabilities(active);
        return caps != null && caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI);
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

    public String connectAp(String ssid, String passphrase) {
        if (cm == null) {
            return "ERROR:WLED_AP_CONNECT_FAILED:ConnectivityManager unavailable";
        }
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
            return "ERROR:WLED_AP_CONNECT_FAILED:WifiNetworkSpecifier requires Android 10+";
        }
        disconnectAp();

        String cleanSsid = ssid != null && !ssid.trim().isEmpty() ? ssid.trim() : "WLED-AP";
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
            // Bounded strictly below Go RPC timeout (25s) and UI Bridge timeout (30s).
            cm.requestNetwork(req, cb, 18000);
        } catch (Exception e) {
            synchronized (apLock) {
                cancelled.set(true);
                if (apCallback == cb) apCallback = null;
                if (apLatch == latch) apLatch = null;
            }
            return "ERROR:WLED_AP_CONNECT_FAILED:" + e.getMessage();
        }

        try {
            latch.await(19, TimeUnit.SECONDS);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            cancelled.set(true);
            disconnectAp();
            return "ERROR:WLED_AP_CONNECT_FAILED:Interrupted";
        }

        boolean ok;
        synchronized (apLock) {
            ok = !cancelled.get() && !unavailable[0] && bound[0] != null && apNetwork != null;
            if (!ok) {
                cancelled.set(true);
            }
        }
        if (!ok) {
            disconnectAp();
            return "ERROR:WLED_AP_CONNECT_FAILED:Could not join " + cleanSsid;
        }

        NativeCore c = core;
        if (c != null) {
            c.nativeOnLanState("wifi", "", cleanSsid);
        }
        return "4.3.2.1";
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
