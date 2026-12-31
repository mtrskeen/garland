package io.github.mtrskeen.garland;

import android.Manifest;
import android.annotation.SuppressLint;
import android.app.Activity;
import android.app.Dialog;
import android.bluetooth.BluetoothAdapter;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Context;
import android.content.Intent;
import android.content.res.AssetManager;
import android.graphics.Color;
import android.graphics.Insets;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.provider.Settings;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.Window;
import android.view.WindowInsets;
import android.webkit.JavascriptInterface;
import android.webkit.WebMessage;
import android.webkit.WebMessagePort;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;
import android.window.OnBackInvokedCallback;
import android.window.OnBackInvokedDispatcher;

import java.io.ByteArrayInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.util.Locale;

/**
 * Main fullscreen dark WebView activity hosting the offline Garland UI and
 * wiring WebMessagePort / JavascriptInterface IPC, WindowInsets, back navigation,
 * clipboard sharing, and in-app local WLED /settings viewer.
 */
public final class MainActivity extends Activity implements NativeCore.MessageListener, BleBridge.PermissionRequester, MicBridge.PermissionRequester {
    private static final String APP_ORIGIN = "https://appassets.garland.local";
    private static final String APP_HOST = "appassets.garland.local";
    private static final int REQ_BLE_PERMS = 1001;
    private static final int REQ_ENABLE_BT = 1002;
    private static final int REQ_MIC_PERM = 1003;

    private final Handler mainHandler = new Handler(Looper.getMainLooper());
    private WebView webView;
    private BleBridge bleBridge;
    private WledNetBridge netBridge;
    private MicBridge micBridge;
    private AppUpdater appUpdater;
    private NativeCore core;
    private WebMessagePort corePort;
    private float insetTopDp = 0f;
    private float insetBottomDp = 0f;
    private OnBackInvokedCallback backCallback;

    @SuppressLint({"SetJavaScriptEnabled", "AddJavascriptInterface"})
    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        configureEdgeToEdge();

        bleBridge = new BleBridge(this, this);
        netBridge = new WledNetBridge(this);
        micBridge = new MicBridge(this, this);
        appUpdater = new AppUpdater(this);
        core = new NativeCore(this, bleBridge, netBridge, micBridge);
        bleBridge.attachCore(core);
        netBridge.attachCore(core);
        micBridge.attachCore(core);

        String dataDir = getFilesDir().getAbsolutePath();
        core.nativeInit(dataDir, core);

        webView = new WebView(this);
        webView.setBackgroundColor(Color.parseColor("#0B0C0E"));
        webView.setOverScrollMode(View.OVER_SCROLL_NEVER);

        WebSettings settings = webView.getSettings();
        settings.setJavaScriptEnabled(true);
        settings.setDomStorageEnabled(true);
        settings.setAllowFileAccess(false);
        settings.setAllowContentAccess(false);
        settings.setMediaPlaybackRequiresUserGesture(true);
        settings.setSupportZoom(false);
        settings.setBuiltInZoomControls(false);
        settings.setDisplayZoomControls(false);

        webView.addJavascriptInterface(new GarlandJsInterface(), "GarlandNative");
        webView.setWebViewClient(new OfflineAssetsClient(getAssets()));

        webView.setOnApplyWindowInsetsListener((v, insets) -> {
            float density = getResources().getDisplayMetrics().density;
            if (density <= 0f) density = 1f;
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                Insets bars = insets.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout());
                insetTopDp = bars.top / density;
                insetBottomDp = bars.bottom / density;
            } else {
                insetTopDp = insets.getSystemWindowInsetTop() / density;
                insetBottomDp = insets.getSystemWindowInsetBottom() / density;
            }
            pushInsetsToUI();
            return insets;
        });

        setContentView(webView);
        registerBackHandler();
        webView.loadUrl(APP_ORIGIN + "/index.html");
    }

    private void configureEdgeToEdge() {
        Window w = getWindow();
        w.setStatusBarColor(Color.TRANSPARENT);
        w.setNavigationBarColor(Color.TRANSPARENT);
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            w.setDecorFitsSystemWindows(false);
        } else {
            w.getDecorView().setSystemUiVisibility(
                View.SYSTEM_UI_FLAG_LAYOUT_STABLE
                    | View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN
                    | View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION
            );
        }
    }

    private void registerBackHandler() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            backCallback = this::handleUiBack;
            getOnBackInvokedDispatcher().registerOnBackInvokedCallback(
                OnBackInvokedDispatcher.PRIORITY_DEFAULT, backCallback
            );
        }
    }

    @SuppressWarnings("deprecation")
    @Override
    public void onBackPressed() {
        handleUiBack();
    }

    private void handleUiBack() {
        if (webView == null) {
            finish();
            return;
        }
        webView.evaluateJavascript("window.GarlandUI ? window.GarlandUI.back() : false", value -> {
            if ("false".equals(value) || "null".equals(value)) {
                finish();
            }
        });
    }

    private void attachMessageChannel() {
        if (webView == null) return;
        if (corePort != null) {
            try { corePort.close(); } catch (Exception ignored) {}
            corePort = null;
        }
        WebMessagePort[] channel = webView.createWebMessageChannel();
        corePort = channel[0];
        corePort.setWebMessageCallback(new WebMessagePort.WebMessageCallback() {
            @Override
            public void onMessage(WebMessagePort port, WebMessage message) {
                if (message != null && message.getData() != null && core != null) {
                    core.nativeHandleRequest(message.getData());
                }
            }
        });
        webView.postWebMessage(
            new WebMessage("garland:port", new WebMessagePort[]{channel[1]}),
            Uri.parse(APP_ORIGIN)
        );
    }

    private void pushInsetsToUI() {
        if (webView == null) return;
        final String js = String.format(
            Locale.US,
            "if(window.GarlandUI&&window.GarlandUI.setInsets){window.GarlandUI.setInsets(%.1f,%.1f);}",
            insetTopDp, insetBottomDp
        );
        mainHandler.post(() -> {
            if (webView != null) {
                webView.evaluateJavascript(js, null);
            }
        });
    }

    @Override
    public void onCoreMessage(String json) {
        if (json == null) return;
        mainHandler.post(() -> {
            WebMessagePort p = corePort;
            if (p != null) {
                try {
                    p.postMessage(new WebMessage(json));
                } catch (Exception ignored) {
                }
            }
        });
    }

    @SuppressLint("SetJavaScriptEnabled")
    @Override
    public String openNativeSettings(String url) {
        if (url == null || (!url.startsWith("http://") && !url.startsWith("https://"))) {
            return "ERROR:INVALID_PARAMS:Invalid WLED settings URL";
        }
        mainHandler.post(() -> {
            Dialog dlg = new Dialog(MainActivity.this, android.R.style.Theme_DeviceDefault_NoActionBar);
            LinearLayout root = new LinearLayout(MainActivity.this);
            root.setOrientation(LinearLayout.VERTICAL);
            root.setBackgroundColor(Color.parseColor("#0B0C0E"));

            LinearLayout bar = new LinearLayout(MainActivity.this);
            bar.setOrientation(LinearLayout.HORIZONTAL);
            bar.setGravity(Gravity.CENTER_VERTICAL);
            int pad = (int) (12 * getResources().getDisplayMetrics().density);
            bar.setPadding(pad, pad, pad, pad);
            bar.setBackgroundColor(Color.parseColor("#14161A"));

            TextView title = new TextView(MainActivity.this);
            title.setText(url);
            title.setTextColor(Color.WHITE);
            title.setTextSize(14f);
            LinearLayout.LayoutParams tlp = new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f);
            bar.addView(title, tlp);

            Button closeBtn = new Button(MainActivity.this);
            closeBtn.setText("×");
            closeBtn.setOnClickListener(v -> dlg.dismiss());
            bar.addView(closeBtn);

            WebView wledWeb = new WebView(MainActivity.this);
            wledWeb.setBackgroundColor(Color.parseColor("#0B0C0E"));
            wledWeb.getSettings().setJavaScriptEnabled(true);
            wledWeb.getSettings().setDomStorageEnabled(true);
            wledWeb.setWebViewClient(new WebViewClient());
            wledWeb.loadUrl(url);

            root.addView(bar, new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));
            root.addView(wledWeb, new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f));
            dlg.setContentView(root);
            dlg.setOnDismissListener(d -> wledWeb.destroy());
            dlg.show();
        });
        return "";
    }

    @Override
    public String shareText(String title, String text) {
        mainHandler.post(() -> {
            copyToClipboard(text);
            Intent send = new Intent(Intent.ACTION_SEND);
            send.setType("application/json");
            send.putExtra(Intent.EXTRA_SUBJECT, title != null ? title : "Garland");
            send.putExtra(Intent.EXTRA_TEXT, text != null ? text : "");
            startActivity(Intent.createChooser(send, title != null ? title : "Garland"));
        });
        return "";
    }

    @Override
    public String installApk(String apkPath) {
        return appUpdater != null ? appUpdater.installApk(apkPath) : "ERROR:UNSUPPORTED_CAPABILITY:Updater unavailable";
    }

    private void copyToClipboard(String text) {
        ClipboardManager cm = (ClipboardManager) getSystemService(Context.CLIPBOARD_SERVICE);
        if (cm != null && text != null) {
            cm.setPrimaryClip(ClipData.newPlainText("Garland", text));
        }
    }

    @Override
    public void requestBlePermissions() {
        mainHandler.post(() -> {
            if (Build.VERSION.SDK_INT >= 31) {
                requestPermissions(new String[]{
                    Manifest.permission.BLUETOOTH_SCAN,
                    Manifest.permission.BLUETOOTH_CONNECT
                }, REQ_BLE_PERMS);
            } else {
                requestPermissions(new String[]{
                    Manifest.permission.ACCESS_FINE_LOCATION
                }, REQ_BLE_PERMS);
            }
        });
    }

    @SuppressLint("MissingPermission")
    @Override
    public void requestEnableBluetooth() {
        mainHandler.post(() -> {
            try {
                Intent enableBt = new Intent(BluetoothAdapter.ACTION_REQUEST_ENABLE);
                startActivityForResult(enableBt, REQ_ENABLE_BT);
            } catch (Exception ignored) {
            }
        });
    }

    @Override
    public void requestMicPermission() {
        mainHandler.post(() -> requestPermissions(new String[]{Manifest.permission.RECORD_AUDIO}, REQ_MIC_PERM));
    }

    @Override
    public void onRequestPermissionsResult(int requestCode, String[] permissions, int[] grantResults) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults);
        if (requestCode == REQ_BLE_PERMS && core != null && bleBridge != null) {
            core.nativeOnBleAdapterState(bleBridge.adapterState());
        } else if (requestCode == REQ_MIC_PERM && core != null && micBridge != null) {
            core.nativeOnMicPermissionResult(micBridge.hasPermission());
        }
    }

    @Override
    protected void onActivityResult(int requestCode, int resultCode, Intent data) {
        super.onActivityResult(requestCode, resultCode, data);
        if (requestCode == REQ_ENABLE_BT && core != null && bleBridge != null) {
            core.nativeOnBleAdapterState(bleBridge.adapterState());
        }
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (core != null && bleBridge != null) {
            core.nativeOnBleAdapterState(bleBridge.adapterState());
        }
        if (netBridge != null) {
            netBridge.notifyCurrentState();
        }
        if (appUpdater != null) {
            appUpdater.resumePendingInstall();
        }
    }

    @Override
    protected void onDestroy() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU && backCallback != null) {
            getOnBackInvokedDispatcher().unregisterOnBackInvokedCallback(backCallback);
        }
        if (corePort != null) {
            try { corePort.close(); } catch (Exception ignored) {}
            corePort = null;
        }
        if (core != null) {
            core.nativeShutdown();
        }
        if (micBridge != null) {
            micBridge.stop();
        }
        if (bleBridge != null) {
            bleBridge.closeAll();
        }
        if (netBridge != null) {
            netBridge.shutdown();
        }
        if (appUpdater != null) {
            appUpdater.shutdown();
        }
        if (webView != null) {
            webView.destroy();
            webView = null;
        }
        super.onDestroy();
    }

    private final class GarlandJsInterface {
        @JavascriptInterface
        public void postMessage(String json) {
            if (core != null && json != null) {
                core.nativeHandleRequest(json);
            }
        }

        @JavascriptInterface
        public void copyText(String text) {
            mainHandler.post(() -> copyToClipboard(text));
        }

        @JavascriptInterface
        public void openAppSettings() {
            mainHandler.post(() -> {
                try {
                    Intent i = new Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS);
                    i.setData(Uri.fromParts("package", getPackageName(), null));
                    startActivity(i);
                } catch (Exception ignored) {
                }
            });
        }
    }

    private final class OfflineAssetsClient extends WebViewClient {
        private final AssetManager assets;

        OfflineAssetsClient(AssetManager assets) {
            this.assets = assets;
        }

        @Override
        public WebResourceResponse shouldInterceptRequest(WebView view, WebResourceRequest request) {
            Uri uri = request.getUrl();
            if (uri == null || !APP_HOST.equals(uri.getHost())) {
                return new WebResourceResponse("text/plain", "utf-8", 403, "Forbidden", null, new ByteArrayInputStream(new byte[0]));
            }
            String path = uri.getPath();
            if (path == null || path.equals("/") || path.isEmpty()) {
                path = "/index.html";
            }
            if (path.contains("..")) {
                return new WebResourceResponse("text/plain", "utf-8", 400, "Bad Request", null, new ByteArrayInputStream(new byte[0]));
            }
            String assetPath = "ui" + path;
            try {
                InputStream is = assets.open(assetPath);
                return new WebResourceResponse(mimeType(assetPath), "utf-8", is);
            } catch (IOException e) {
                return new WebResourceResponse("text/plain", "utf-8", 404, "Not Found", null, new ByteArrayInputStream(new byte[0]));
            }
        }

        @Override
        public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
            Uri uri = request.getUrl();
            return uri == null || !APP_HOST.equals(uri.getHost());
        }

        @Override
        public void onPageFinished(WebView view, String url) {
            super.onPageFinished(view, url);
            attachMessageChannel();
            pushInsetsToUI();
        }
    }

    private static String mimeType(String path) {
        if (path.endsWith(".html")) return "text/html";
        if (path.endsWith(".css")) return "text/css";
        if (path.endsWith(".js")) return "application/javascript";
        if (path.endsWith(".json")) return "application/json";
        if (path.endsWith(".svg")) return "image/svg+xml";
        if (path.endsWith(".png")) return "image/png";
        return "application/octet-stream";
    }
}
