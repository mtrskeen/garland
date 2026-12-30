package io.github.mtrskeen.garland;

import android.Manifest;
import android.annotation.SuppressLint;
import android.bluetooth.BluetoothAdapter;
import android.bluetooth.BluetoothDevice;
import android.bluetooth.BluetoothGatt;
import android.bluetooth.BluetoothGattCallback;
import android.bluetooth.BluetoothGattCharacteristic;
import android.bluetooth.BluetoothGattDescriptor;
import android.bluetooth.BluetoothGattService;
import android.bluetooth.BluetoothManager;
import android.bluetooth.BluetoothProfile;
import android.bluetooth.le.BluetoothLeScanner;
import android.bluetooth.le.ScanCallback;
import android.bluetooth.le.ScanResult;
import android.bluetooth.le.ScanSettings;
import android.content.Context;
import android.content.pm.PackageManager;
import android.os.Build;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.UUID;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.locks.ReentrantLock;

/**
 * Thin Android BLE GATT bridge exposing BluetoothLeScanner and serialized
 * BluetoothGatt operations to the native Go core.
 */
@SuppressLint("MissingPermission")
public final class BleBridge {
    private static final UUID CCCD_UUID = UUID.fromString("00002902-0000-1000-8000-00805f9b34fb");

    public interface PermissionRequester {
        void requestBlePermissions();
        void requestEnableBluetooth();
    }

    private final Context ctx;
    private final PermissionRequester requester;
    private final BluetoothAdapter adapter;
    private final Map<String, GattConn> connections = new ConcurrentHashMap<>();

    private volatile NativeCore core;
    private volatile ScanCallback activeScanCallback;

    public BleBridge(Context ctx, PermissionRequester requester) {
        this.ctx = ctx.getApplicationContext();
        this.requester = requester;
        BluetoothManager bm = (BluetoothManager) this.ctx.getSystemService(Context.BLUETOOTH_SERVICE);
        this.adapter = bm != null ? bm.getAdapter() : null;
    }

    public void attachCore(NativeCore core) {
        this.core = core;
    }

    public boolean hasPermissions() {
        if (Build.VERSION.SDK_INT >= 31) {
            return ctx.checkSelfPermission(Manifest.permission.BLUETOOTH_SCAN) == PackageManager.PERMISSION_GRANTED
                && ctx.checkSelfPermission(Manifest.permission.BLUETOOTH_CONNECT) == PackageManager.PERMISSION_GRANTED;
        }
        return ctx.checkSelfPermission(Manifest.permission.ACCESS_FINE_LOCATION) == PackageManager.PERMISSION_GRANTED;
    }

    public String adapterState() {
        if (!hasPermissions()) {
            return "permissions_missing";
        }
        if (adapter == null || !adapter.isEnabled()) {
            return "off";
        }
        return "on";
    }

    public String startScan() {
        if (!hasPermissions()) {
            if (requester != null) requester.requestBlePermissions();
            return "ERROR:BLE_PERMISSIONS_DENIED:Bluetooth permissions required";
        }
        if (adapter == null || !adapter.isEnabled()) {
            if (requester != null) requester.requestEnableBluetooth();
            return "ERROR:BLE_ADAPTER_OFF:Bluetooth adapter is off";
        }
        BluetoothLeScanner scanner = adapter.getBluetoothLeScanner();
        if (scanner == null) {
            return "ERROR:BLE_ADAPTER_OFF:BLE scanner unavailable";
        }
        stopScan();

        ScanCallback cb = new ScanCallback() {
            @Override
            public void onScanResult(int callbackType, ScanResult result) {
                deliverScanResult(result);
            }

            @Override
            public void onBatchScanResults(List<ScanResult> results) {
                for (ScanResult r : results) {
                    deliverScanResult(r);
                }
            }
        };
        activeScanCallback = cb;
        ScanSettings settings = new ScanSettings.Builder()
            .setScanMode(ScanSettings.SCAN_MODE_LOW_LATENCY)
            .build();
        try {
            scanner.startScan(null, settings, cb);
            return "";
        } catch (SecurityException se) {
            activeScanCallback = null;
            return "ERROR:BLE_PERMISSIONS_DENIED:" + se.getMessage();
        } catch (Exception e) {
            activeScanCallback = null;
            return "ERROR:BLE_ADAPTER_OFF:" + e.getMessage();
        }
    }

    private void deliverScanResult(ScanResult result) {
        NativeCore c = core;
        if (c == null || result == null || result.getDevice() == null) return;
        String mac = result.getDevice().getAddress();
        if (mac == null) return;
        String name = "";
        if (result.getScanRecord() != null && result.getScanRecord().getDeviceName() != null) {
            name = result.getScanRecord().getDeviceName();
        } else if (result.getDevice().getName() != null) {
            name = result.getDevice().getName();
        }
        byte[] raw = result.getScanRecord() != null ? result.getScanRecord().getBytes() : new byte[0];
        c.nativeOnBleScanResult(mac.toUpperCase(Locale.US), name, result.getRssi(), raw);
    }

    public void stopScan() {
        ScanCallback cb = activeScanCallback;
        activeScanCallback = null;
        if (cb != null && adapter != null && adapter.isEnabled() && hasPermissions()) {
            BluetoothLeScanner scanner = adapter.getBluetoothLeScanner();
            if (scanner != null) {
                try {
                    scanner.stopScan(cb);
                } catch (Exception ignored) {
                }
            }
        }
    }

    public String connect(String mac, int requestMtu) {
        if (!hasPermissions()) {
            return "ERROR:BLE_PERMISSIONS_DENIED:Bluetooth permissions required";
        }
        if (adapter == null || !adapter.isEnabled()) {
            return "ERROR:BLE_ADAPTER_OFF:Bluetooth adapter is off";
        }
        String key = mac.toUpperCase(Locale.US);
        disconnect(key);

        BluetoothDevice device;
        try {
            device = adapter.getRemoteDevice(key);
        } catch (IllegalArgumentException e) {
            return "ERROR:DEVICE_NOT_FOUND:Invalid BLE MAC " + key;
        }

        GattConn conn = new GattConn(key);
        connections.put(key, conn);

        try {
            conn.gatt = device.connectGatt(ctx, false, conn.callback, BluetoothDevice.TRANSPORT_LE);
        } catch (Exception e) {
            connections.remove(key);
            return "ERROR:GATT_DISCOVERY_FAILED:" + e.getMessage();
        }
        if (conn.gatt == null) {
            connections.remove(key);
            return "ERROR:GATT_DISCOVERY_FAILED:connectGatt returned null";
        }

        if (!awaitLatch(conn.connectLatch, 10000)) {
            disconnect(key);
            return "ERROR:DEVICE_BUSY_SINGLE_CONN:BLE connection timed out (controller may be busy)";
        }
        if (!conn.connected) {
            int st = conn.connectStatus;
            disconnect(key);
            if (st == 133 || st == 8 || st == 19 || st == 22) {
                return "ERROR:DEVICE_BUSY_SINGLE_CONN:GATT status " + st;
            }
            return "ERROR:GATT_DISCOVERY_FAILED:GATT connect status " + st;
        }

        // Request high MTU (186 for Zengge / BanlanX Gen 4) before discovering services.
        if (requestMtu > 23) {
            conn.mtuLatch = new CountDownLatch(1);
            if (conn.gatt.requestMtu(requestMtu)) {
                awaitLatch(conn.mtuLatch, 2000);
            }
        }

        conn.discoverLatch = new CountDownLatch(1);
        if (!conn.gatt.discoverServices() || !awaitLatch(conn.discoverLatch, 6000) || conn.discoverStatus != BluetoothGatt.GATT_SUCCESS) {
            disconnect(key);
            return "ERROR:GATT_DISCOVERY_FAILED:Service discovery failed";
        }

        try {
            conn.gatt.requestConnectionPriority(BluetoothGatt.CONNECTION_PRIORITY_HIGH);
            Thread.sleep(250);
        } catch (InterruptedException ie) {
            Thread.currentThread().interrupt();
        } catch (Exception ignored) {
        }

        return serializeGattTree(conn);
    }

    public void disconnect(String mac) {
        if (mac == null) return;
        GattConn conn = connections.remove(mac.toUpperCase(Locale.US));
        if (conn != null) {
            conn.connected = false;
            conn.releaseLatches();
            if (conn.gatt != null) {
                try {
                    conn.gatt.disconnect();
                } catch (Exception ignored) {
                }
                try {
                    conn.gatt.close();
                } catch (Exception ignored) {
                }
            }
        }
    }

    public void closeAll() {
        stopScan();
        for (String key : connections.keySet()) {
            disconnect(key);
        }
    }

    public String write(String mac, String svcUuid, String chrUuid, byte[] data, boolean withResponse) {
        GattConn conn = connections.get(mac.toUpperCase(Locale.US));
        if (conn == null || conn.gatt == null || !conn.connected) {
            return "ERROR:DEVICE_DISCONNECTED:Not connected";
        }
        BluetoothGattCharacteristic ch = findChar(conn.gatt, svcUuid, chrUuid);
        if (ch == null) {
            return "ERROR:GATT_WRITE_FAILED:Characteristic not found " + chrUuid;
        }
        conn.opLock.lock();
        try {
            conn.writeLatch = new CountDownLatch(1);
            conn.writeStatus = -1;
            int writeType = withResponse
                ? BluetoothGattCharacteristic.WRITE_TYPE_DEFAULT
                : BluetoothGattCharacteristic.WRITE_TYPE_NO_RESPONSE;
            if ((ch.getProperties() & BluetoothGattCharacteristic.PROPERTY_WRITE_NO_RESPONSE) == 0) {
                writeType = BluetoothGattCharacteristic.WRITE_TYPE_DEFAULT;
            }
            boolean ok;
            if (Build.VERSION.SDK_INT >= 33) {
                ok = conn.gatt.writeCharacteristic(ch, data, writeType) == BluetoothGatt.GATT_SUCCESS;
            } else {
                ch.setWriteType(writeType);
                ch.setValue(data);
                ok = conn.gatt.writeCharacteristic(ch);
            }
            if (!ok) {
                return "ERROR:GATT_WRITE_FAILED:writeCharacteristic rejected";
            }
            if (!awaitLatch(conn.writeLatch, 4000)) {
                return "ERROR:GATT_TIMEOUT:onCharacteristicWrite timeout";
            }
            if (!conn.connected) {
                return "ERROR:DEVICE_DISCONNECTED:Disconnected during write";
            }
            if (conn.writeStatus != BluetoothGatt.GATT_SUCCESS) {
                return "ERROR:GATT_WRITE_FAILED:GATT write status " + conn.writeStatus;
            }
            return "";
        } finally {
            conn.opLock.unlock();
        }
    }

    public String subscribe(String mac, String svcUuid, String chrUuid) {
        GattConn conn = connections.get(mac.toUpperCase(Locale.US));
        if (conn == null || conn.gatt == null || !conn.connected) {
            return "ERROR:DEVICE_DISCONNECTED:Not connected";
        }
        BluetoothGattCharacteristic ch = findChar(conn.gatt, svcUuid, chrUuid);
        if (ch == null) {
            return "ERROR:GATT_DISCOVERY_FAILED:Notify characteristic not found " + chrUuid;
        }
        int props = ch.getProperties();
        boolean hasNotify = (props & BluetoothGattCharacteristic.PROPERTY_NOTIFY) != 0;
        boolean hasIndicate = (props & BluetoothGattCharacteristic.PROPERTY_INDICATE) != 0;
        if (!hasNotify && !hasIndicate) {
            return "ERROR:UNSUPPORTED_CAPABILITY:Characteristic has neither NOTIFY nor INDICATE " + chrUuid;
        }
        byte[] cccdVal = hasNotify
            ? BluetoothGattDescriptor.ENABLE_NOTIFICATION_VALUE
            : BluetoothGattDescriptor.ENABLE_INDICATION_VALUE;
        conn.opLock.lock();
        try {
            conn.gatt.setCharacteristicNotification(ch, true);
            BluetoothGattDescriptor cccd = ch.getDescriptor(CCCD_UUID);
            if (cccd != null) {
                conn.descLatch = new CountDownLatch(1);
                conn.descStatus = -1;
                boolean ok;
                if (Build.VERSION.SDK_INT >= 33) {
                    ok = conn.gatt.writeDescriptor(cccd, cccdVal) == BluetoothGatt.GATT_SUCCESS;
                } else {
                    cccd.setValue(cccdVal);
                    ok = conn.gatt.writeDescriptor(cccd);
                }
                if (!ok) {
                    return "ERROR:GATT_WRITE_FAILED:writeDescriptor rejected";
                }
                if (!awaitLatch(conn.descLatch, 3000)) {
                    return "ERROR:GATT_TIMEOUT:onDescriptorWrite timeout";
                }
                if (!conn.connected) {
                    return "ERROR:DEVICE_DISCONNECTED:Disconnected during descriptor write";
                }
                if (conn.descStatus != BluetoothGatt.GATT_SUCCESS) {
                    return "ERROR:GATT_WRITE_FAILED:GATT descriptor status " + conn.descStatus;
                }
            }
            return "";
        } finally {
            conn.opLock.unlock();
        }
    }

    public String read(String mac, String svcUuid, String chrUuid) {
        GattConn conn = connections.get(mac.toUpperCase(Locale.US));
        if (conn == null || conn.gatt == null || !conn.connected) {
            return "ERROR:DEVICE_DISCONNECTED:Not connected";
        }
        BluetoothGattCharacteristic ch = findChar(conn.gatt, svcUuid, chrUuid);
        if (ch == null) {
            return "ERROR:GATT_DISCOVERY_FAILED:Characteristic not found " + chrUuid;
        }
        if ((ch.getProperties() & BluetoothGattCharacteristic.PROPERTY_READ) == 0) {
            return "ERROR:UNSUPPORTED_CAPABILITY:Characteristic is not readable " + chrUuid;
        }
        conn.opLock.lock();
        try {
            conn.readLatch = new CountDownLatch(1);
            conn.readStatus = -1;
            conn.readValue = null;
            if (!conn.gatt.readCharacteristic(ch)) {
                return "ERROR:GATT_DISCOVERY_FAILED:readCharacteristic rejected";
            }
            if (!awaitLatch(conn.readLatch, 1500)) {
                return "ERROR:GATT_TIMEOUT:onCharacteristicRead timeout";
            }
            if (!conn.connected) {
                return "ERROR:DEVICE_DISCONNECTED:Disconnected during read";
            }
            if (conn.readStatus != BluetoothGatt.GATT_SUCCESS) {
                return "ERROR:GATT_DISCOVERY_FAILED:GATT read status " + conn.readStatus;
            }
            return "OK:" + toHex(conn.readValue);
        } finally {
            conn.opLock.unlock();
        }
    }

    public String inspectGatt(String mac) {
        GattConn conn = connections.get(mac.toUpperCase(Locale.US));
        if (conn == null || conn.gatt == null) {
            return "ERROR:DEVICE_DISCONNECTED:Not connected";
        }
        return serializeGattTree(conn);
    }

    private BluetoothGattCharacteristic findChar(BluetoothGatt gatt, String svcUuid, String chrUuid) {
        if (chrUuid == null || chrUuid.isEmpty()) return null;
        String wantSvc = svcUuid != null ? svcUuid.toLowerCase(Locale.US) : "";
        String wantChr = chrUuid.toLowerCase(Locale.US);
        if (!wantSvc.isEmpty()) {
            try {
                BluetoothGattService svc = gatt.getService(UUID.fromString(svcUuid));
                if (svc != null) {
                    BluetoothGattCharacteristic ch = svc.getCharacteristic(UUID.fromString(chrUuid));
                    if (ch != null) return ch;
                }
            } catch (IllegalArgumentException ignored) {
            }
            for (BluetoothGattService svc : gatt.getServices()) {
                String gotSvc = svc.getUuid().toString().toLowerCase(Locale.US);
                if (!gotSvc.equals(wantSvc) && !shortUuid(svc.getUuid()).equals(wantSvc) && !gotSvc.contains(wantSvc)) {
                    continue;
                }
                for (BluetoothGattCharacteristic ch : svc.getCharacteristics()) {
                    String gotChr = ch.getUuid().toString().toLowerCase(Locale.US);
                    if (gotChr.equals(wantChr) || shortUuid(ch.getUuid()).equals(wantChr) || gotChr.contains(wantChr)) {
                        return ch;
                    }
                }
            }
        }
        for (BluetoothGattService svc : gatt.getServices()) {
            for (BluetoothGattCharacteristic ch : svc.getCharacteristics()) {
                String got = ch.getUuid().toString().toLowerCase(Locale.US);
                if (got.equals(wantChr) || shortUuid(ch.getUuid()).equals(wantChr) || got.contains(wantChr)) {
                    return ch;
                }
            }
        }
        return null;
    }

    private static String toHex(byte[] data) {
        if (data == null || data.length == 0) return "";
        StringBuilder sb = new StringBuilder(data.length * 2);
        for (byte b : data) {
            sb.append(String.format(Locale.US, "%02X", b & 0xFF));
        }
        return sb.toString();
    }

    private String serializeGattTree(GattConn conn) {
        try {
            JSONObject root = new JSONObject();
            root.put("mtu", conn.mtu);
            JSONArray services = new JSONArray();
            if (conn.gatt != null) {
                for (BluetoothGattService sv : conn.gatt.getServices()) {
                    JSONObject svObj = new JSONObject();
                    svObj.put("uuid", sv.getUuid().toString().toLowerCase(Locale.US));
                    JSONArray chars = new JSONArray();
                    for (BluetoothGattCharacteristic ch : sv.getCharacteristics()) {
                        JSONObject chObj = new JSONObject();
                        chObj.put("uuid", shortUuid(ch.getUuid()));
                        chObj.put("props", propsArray(ch.getProperties()));
                        List<BluetoothGattDescriptor> descs = ch.getDescriptors();
                        if (descs != null && !descs.isEmpty()) {
                            JSONArray dArr = new JSONArray();
                            for (BluetoothGattDescriptor d : descs) {
                                dArr.put(shortUuid(d.getUuid()));
                            }
                            chObj.put("desc", dArr);
                        }
                        chars.put(chObj);
                    }
                    svObj.put("chars", chars);
                    services.put(svObj);
                }
            }
            root.put("services", services);
            return root.toString();
        } catch (Exception e) {
            return "{\"mtu\":23,\"services\":[]}";
        }
    }

    private static String shortUuid(UUID uuid) {
        String s = uuid.toString().toLowerCase(Locale.US);
        if (s.startsWith("0000") && s.endsWith("-0000-1000-8000-00805f9b34fb")) {
            return s.substring(4, 8);
        }
        return s;
    }

    private static JSONArray propsArray(int p) {
        JSONArray a = new JSONArray();
        if ((p & BluetoothGattCharacteristic.PROPERTY_READ) != 0) a.put("R");
        if ((p & BluetoothGattCharacteristic.PROPERTY_WRITE) != 0) a.put("W");
        if ((p & BluetoothGattCharacteristic.PROPERTY_WRITE_NO_RESPONSE) != 0) a.put("WNR");
        if ((p & BluetoothGattCharacteristic.PROPERTY_NOTIFY) != 0) a.put("N");
        if ((p & BluetoothGattCharacteristic.PROPERTY_INDICATE) != 0) a.put("I");
        return a;
    }

    private static boolean awaitLatch(CountDownLatch latch, long timeoutMs) {
        if (latch == null) return false;
        try {
            return latch.await(timeoutMs, TimeUnit.MILLISECONDS);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            return false;
        }
    }

    private final class GattConn {
        final String mac;
        final ReentrantLock opLock = new ReentrantLock();
        final CountDownLatch connectLatch = new CountDownLatch(1);
        volatile BluetoothGatt gatt;
        volatile boolean connected;
        volatile int connectStatus;
        volatile int mtu = 23;
        volatile CountDownLatch mtuLatch;
        volatile CountDownLatch discoverLatch;
        volatile int discoverStatus = -1;
        volatile CountDownLatch writeLatch;
        volatile int writeStatus = -1;
        volatile CountDownLatch descLatch;
        volatile int descStatus = -1;
        volatile CountDownLatch readLatch;
        volatile int readStatus = -1;
        volatile byte[] readValue;

        GattConn(String mac) {
            this.mac = mac;
        }

        void releaseLatches() {
            connectLatch.countDown();
            if (mtuLatch != null) mtuLatch.countDown();
            if (discoverLatch != null) discoverLatch.countDown();
            if (writeLatch != null) writeLatch.countDown();
            if (descLatch != null) descLatch.countDown();
            if (readLatch != null) readLatch.countDown();
        }

        final BluetoothGattCallback callback = new BluetoothGattCallback() {
            @Override
            public void onConnectionStateChange(BluetoothGatt g, int status, int newState) {
                connectStatus = status;
                if (newState == BluetoothProfile.STATE_CONNECTED && status == BluetoothGatt.GATT_SUCCESS) {
                    connected = true;
                    connectLatch.countDown();
                } else if (newState == BluetoothProfile.STATE_DISCONNECTED) {
                    boolean wasConnected = connected;
                    connected = false;
                    releaseLatches();
                    if (wasConnected && core != null) {
                        connections.remove(mac, GattConn.this);
                        try { g.close(); } catch (Exception ignored) {}
                        core.nativeOnBleDisconnected(mac);
                    }
                }
            }

            @Override
            public void onMtuChanged(BluetoothGatt g, int newMtu, int status) {
                if (status == BluetoothGatt.GATT_SUCCESS && newMtu > 0) {
                    mtu = newMtu;
                }
                if (mtuLatch != null) mtuLatch.countDown();
            }

            @Override
            public void onServicesDiscovered(BluetoothGatt g, int status) {
                discoverStatus = status;
                if (discoverLatch != null) discoverLatch.countDown();
            }

            @Override
            public void onCharacteristicWrite(BluetoothGatt g, BluetoothGattCharacteristic c, int status) {
                writeStatus = status;
                if (writeLatch != null) writeLatch.countDown();
            }

            @Override
            public void onDescriptorWrite(BluetoothGatt g, BluetoothGattDescriptor d, int status) {
                descStatus = status;
                if (descLatch != null) descLatch.countDown();
            }

            @Override
            public void onCharacteristicRead(BluetoothGatt g, BluetoothGattCharacteristic c, byte[] value, int status) {
                readStatus = status;
                readValue = value != null ? value.clone() : new byte[0];
                if (readLatch != null) readLatch.countDown();
            }

            @SuppressWarnings("deprecation")
            @Override
            public void onCharacteristicRead(BluetoothGatt g, BluetoothGattCharacteristic c, int status) {
                if (Build.VERSION.SDK_INT < 33) {
                    readStatus = status;
                    byte[] val = c.getValue();
                    readValue = val != null ? val.clone() : new byte[0];
                    if (readLatch != null) readLatch.countDown();
                }
            }

            @Override
            public void onCharacteristicChanged(BluetoothGatt g, BluetoothGattCharacteristic c, byte[] value) {
                if (core != null && value != null) {
                    core.nativeOnBleNotify(mac, c.getUuid().toString().toLowerCase(Locale.US), value);
                }
            }

            @SuppressWarnings("deprecation")
            @Override
            public void onCharacteristicChanged(BluetoothGatt g, BluetoothGattCharacteristic c) {
                if (Build.VERSION.SDK_INT < 33 && core != null) {
                    byte[] val = c.getValue();
                    if (val != null) {
                        core.nativeOnBleNotify(mac, c.getUuid().toString().toLowerCase(Locale.US), val);
                    }
                }
            }
        };
    }
}
