package io.github.mtrskeen.garland;

/**
 * JNI bridge between the Android Java shell and the native Go core (libgarland.so).
 */
public final class NativeCore {
    static {
        System.loadLibrary("garland");
    }

    public interface MessageListener {
        void onCoreMessage(String json);
        String openNativeSettings(String url);
        String shareText(String title, String text);
        String installApk(String apkPath);
    }

    private final MessageListener uiListener;
    private final BleBridge ble;
    private final WledNetBridge net;
    private final MicBridge mic;

    public NativeCore(MessageListener uiListener, BleBridge ble, WledNetBridge net, MicBridge mic) {
        this.uiListener = uiListener;
        this.ble = ble;
        this.net = net;
        this.mic = mic;
    }

    public native boolean nativeInit(String dataDir, NativeCore host);
    public native void nativeShutdown();
    public native void nativeHandleRequest(String reqJson);

    public native void nativeOnBleAdapterState(String state);
    public native void nativeOnBleScanResult(String mac, String name, int rssi, byte[] scanRecord);
    public native void nativeOnBleNotify(String mac, String charUuid, byte[] data);
    public native void nativeOnBleDisconnected(String mac);
    public native void nativeOnMdnsFound(String name, String host, String ip, int port);
    public native void nativeOnLanState(String network, String ssid, String apSsid);
    public native void nativeOnPhoneAudio(int level, boolean beat);
    public native void nativeOnMicPermissionResult(boolean granted);

    // --- Callbacks invoked from Go via JNI (cmd/garlandjni/jni_bridge.c) ---

    public void onCoreMessage(String json) {
        if (uiListener != null) {
            uiListener.onCoreMessage(json);
        }
    }

    public String bleAdapterState() {
        return ble != null ? ble.adapterState() : "off";
    }

    public String bleStartScan() {
        return ble != null ? ble.startScan() : "ERROR:BLE_ADAPTER_OFF:BLE bridge unavailable";
    }

    public void bleStopScan() {
        if (ble != null) {
            ble.stopScan();
        }
    }

    public String bleConnect(String mac, int mtu) {
        return ble != null ? ble.connect(mac, mtu) : "ERROR:BLE_ADAPTER_OFF:BLE bridge unavailable";
    }

    public void bleDisconnect(String mac) {
        if (ble != null) {
            ble.disconnect(mac);
        }
    }

    public String bleWrite(String mac, String svcUuid, String chrUuid, byte[] data, boolean withResponse) {
        return ble != null ? ble.write(mac, svcUuid, chrUuid, data, withResponse) : "ERROR:DEVICE_DISCONNECTED:BLE bridge unavailable";
    }

    public String bleSubscribe(String mac, String svcUuid, String chrUuid) {
        return ble != null ? ble.subscribe(mac, svcUuid, chrUuid) : "ERROR:DEVICE_DISCONNECTED:BLE bridge unavailable";
    }

    public String bleRead(String mac, String svcUuid, String chrUuid) {
        return ble != null ? ble.read(mac, svcUuid, chrUuid) : "ERROR:DEVICE_DISCONNECTED:BLE bridge unavailable";
    }

    public String bleInspectGatt(String mac) {
        return ble != null ? ble.inspectGatt(mac) : "ERROR:DEVICE_NOT_FOUND:BLE bridge unavailable";
    }

    public String netStateJson() {
        return net != null ? net.stateJson() : "{\"network\":\"unavailable\",\"ssid\":\"\",\"apSsid\":\"\"}";
    }

    public String netStartMdns() {
        return net != null ? net.startMdns() : "ERROR:LAN_UNAVAILABLE:Network bridge unavailable";
    }

    public void netStopMdns() {
        if (net != null) {
            net.stopMdns();
        }
    }

    public String netConnectAp(String ssid, String passphrase) {
        return net != null ? net.connectAp(ssid, passphrase) : "ERROR:WLED_AP_CONNECT_FAILED:Network bridge unavailable";
    }

    public void netDisconnectAp() {
        if (net != null) {
            net.disconnectAp();
        }
    }

    public long netTargetWifiHandle(boolean preferAp) {
        return net != null ? net.getTargetWifiNetworkHandle(preferAp) : 0L;
    }

    public long netInternetHandle() {
        return net != null ? net.getInternetNetworkHandle() : 0L;
    }

    public String netOpenSettings(String url) {
        return uiListener != null ? uiListener.openNativeSettings(url) : "ERROR:WLED_HOST_UNREACHABLE:UI unavailable";
    }

    public String netShareText(String title, String text) {
        return uiListener != null ? uiListener.shareText(title, text) : "";
    }

    public String netInstallApk(String apkPath) {
        return uiListener != null ? uiListener.installApk(apkPath) : "ERROR:UNSUPPORTED_CAPABILITY:Installer unavailable";
    }

    public String audioStart() {
        return mic != null ? mic.start() : "ERROR:UNSUPPORTED_CAPABILITY:Mic bridge unavailable";
    }

    public void audioStop() {
        if (mic != null) {
            mic.stop();
        }
    }
}
