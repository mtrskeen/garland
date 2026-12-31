package io.github.mtrskeen.garland;

import android.app.Activity;
import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.pm.PackageInfo;
import android.content.pm.PackageInstaller;
import android.content.pm.PackageManager;
import android.content.pm.Signature;
import android.content.pm.SigningInfo;
import android.net.Uri;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.provider.Settings;

import java.io.File;
import java.io.FileInputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.security.MessageDigest;
import java.util.HashSet;
import java.util.Set;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * Pure Android PackageInstaller self-updater (API 26..35, zero AndroidX/FileProvider).
 * Verifies the downloaded APK's signing certificate matches the installed package before
 * requesting REQUEST_INSTALL_PACKAGES or committing a PackageInstaller session.
 */
public final class AppUpdater {
    private static final String ACTION_INSTALL_RESULT = "io.github.mtrskeen.garland.INSTALL_RESULT";
    private static final String EXTRA_APK_PATH = "garland_apk_path";

    private final Activity activity;
    private final Handler mainHandler = new Handler(Looper.getMainLooper());
    private final ExecutorService exec = Executors.newSingleThreadExecutor();
    private volatile String pendingApkPath;
    private final BroadcastReceiver resultReceiver;
    private boolean registered;

    public AppUpdater(Activity activity) {
        this.activity = activity;
        this.resultReceiver = new BroadcastReceiver() {
            @Override
            public void onReceive(Context context, Intent intent) {
                if (intent == null || !ACTION_INSTALL_RESULT.equals(intent.getAction())) return;
                int status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE);
                String path = intent.getStringExtra(EXTRA_APK_PATH);
                if (status == PackageInstaller.STATUS_PENDING_USER_ACTION) {
                    @SuppressWarnings("deprecation")
                    Intent confirm = intent.getParcelableExtra(Intent.EXTRA_INTENT);
                    if (confirm != null) {
                        confirm.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                        try {
                            activity.startActivity(confirm);
                        } catch (Exception ignored) {
                        }
                    }
                    return;
                }
                deleteFileQuietly(path);
            }
        };
        IntentFilter filter = new IntentFilter(ACTION_INSTALL_RESULT);
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            activity.registerReceiver(resultReceiver, filter, Context.RECEIVER_NOT_EXPORTED);
        } else {
            activity.registerReceiver(resultReceiver, filter);
        }
        registered = true;
    }

    public String installApk(String apkPath) {
        if (apkPath == null || apkPath.trim().isEmpty()) {
            return "ERROR:INVALID_PARAMS:Empty APK path";
        }
        File apkFile = new File(apkPath);
        if (!apkFile.isFile() || !apkFile.canRead() || apkFile.length() <= 0) {
            return "ERROR:INVALID_PARAMS:APK file not found";
        }

        PackageManager pm = activity.getPackageManager();
        String pkg = activity.getPackageName();

        // 1. Verify package name & signing certificate match the running app BEFORE installing.
        String sigErr = verifyApkMatchesCurrentApp(pm, pkg, apkPath);
        if (sigErr != null) {
            deleteFileQuietly(apkPath);
            return "ERROR:INVALID_PARAMS:" + sigErr;
        }

        // 2. Check Android "Install unknown apps" permission; auto-resume in onResume() once granted.
        if (!pm.canRequestPackageInstalls()) {
            pendingApkPath = apkPath;
            mainHandler.post(() -> {
                try {
                    Intent i = new Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES);
                    i.setData(Uri.parse("package:" + pkg));
                    activity.startActivity(i);
                } catch (Exception ignored) {
                }
            });
            return "ERROR:PENDING_PERMISSION:Grant unknown app installs permission and return";
        }

        // 3. Stream verified APK into a PackageInstaller session.
        PackageInstaller installer = pm.getPackageInstaller();
        PackageInstaller.Session session = null;
        try {
            PackageInstaller.SessionParams params = new PackageInstaller.SessionParams(
                PackageInstaller.SessionParams.MODE_FULL_INSTALL
            );
            params.setAppPackageName(pkg);
            params.setSize(apkFile.length());
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                params.setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_NOT_REQUIRED);
            }
            int sessionId = installer.createSession(params);
            session = installer.openSession(sessionId);
            try (InputStream in = new FileInputStream(apkFile);
                 OutputStream out = session.openWrite("garland-update.apk", 0, apkFile.length())) {
                byte[] buf = new byte[65536];
                int n;
                while ((n = in.read(buf)) > 0) {
                    out.write(buf, 0, n);
                }
                session.fsync(out);
            }
            Intent statusIntent = new Intent(ACTION_INSTALL_RESULT);
            statusIntent.setPackage(pkg);
            statusIntent.putExtra(EXTRA_APK_PATH, apkPath);
            int flags = PendingIntent.FLAG_UPDATE_CURRENT;
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                flags |= PendingIntent.FLAG_MUTABLE;
            }
            PendingIntent pi = PendingIntent.getBroadcast(activity, sessionId, statusIntent, flags);
            session.commit(pi.getIntentSender());
            session.close();
            session = null;
            return "";
        } catch (Exception e) {
            if (session != null) {
                try { session.abandon(); } catch (Exception ignored) {}
                try { session.close(); } catch (Exception ignored) {}
            }
            deleteFileQuietly(apkPath);
            return "ERROR:GATT_WRITE_FAILED:Install failed: " + e.getMessage();
        }
    }

    public void resumePendingInstall() {
        String path = pendingApkPath;
        if (path == null) return;
        PackageManager pm = activity.getPackageManager();
        if (pm != null && pm.canRequestPackageInstalls()) {
            pendingApkPath = null;
            exec.execute(() -> installApk(path));
        }
    }

    public void shutdown() {
        if (registered) {
            registered = false;
            try {
                activity.unregisterReceiver(resultReceiver);
            } catch (Exception ignored) {
            }
        }
        exec.shutdownNow();
    }

    @SuppressWarnings("deprecation")
    private static String verifyApkMatchesCurrentApp(PackageManager pm, String pkg, String apkPath) {
        try {
            int flags = Build.VERSION.SDK_INT >= Build.VERSION_CODES.P
                ? PackageManager.GET_SIGNING_CERTIFICATES
                : PackageManager.GET_SIGNATURES;

            PackageInfo installed = pm.getPackageInfo(pkg, flags);
            PackageInfo archive = pm.getPackageArchiveInfo(apkPath, flags);
            if (archive == null) {
                return "Invalid or corrupted APK archive";
            }
            if (!pkg.equals(archive.packageName)) {
                return "APK package mismatch: " + archive.packageName;
            }
            Set<String> curCerts = extractCertSha256(installed);
            Set<String> newCerts = extractCertSha256(archive);
            if (curCerts.isEmpty() || newCerts.isEmpty()) {
                return "APK signing certificate missing";
            }
            for (String d : newCerts) {
                if (curCerts.contains(d)) {
                    return null;
                }
            }
            return "APK signing certificate does not match installed Garland";
        } catch (Exception e) {
            return "APK verification failed: " + e.getMessage();
        }
    }

    @SuppressWarnings("deprecation")
    private static Set<String> extractCertSha256(PackageInfo info) throws Exception {
        Set<String> out = new HashSet<>();
        if (info == null) return out;
        Signature[] sigs = null;
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            SigningInfo si = info.signingInfo;
            if (si != null) {
                sigs = si.hasMultipleSigners() ? si.getApkContentsSigners() : si.getSigningCertificateHistory();
            }
        }
        if ((sigs == null || sigs.length == 0) && info.signatures != null) {
            sigs = info.signatures;
        }
        if (sigs == null) return out;
        MessageDigest md = MessageDigest.getInstance("SHA-256");
        for (Signature s : sigs) {
            if (s == null) continue;
            byte[] dig = md.digest(s.toByteArray());
            StringBuilder sb = new StringBuilder(dig.length * 2);
            for (byte b : dig) {
                sb.append(String.format("%02x", b & 0xFF));
            }
            out.add(sb.toString());
        }
        return out;
    }

    private static void deleteFileQuietly(String path) {
        if (path == null || path.isEmpty()) return;
        try {
            File f = new File(path);
            if (f.exists()) {
                //noinspection ResultOfMethodCallIgnored
                f.delete();
            }
        } catch (Exception ignored) {
        }
    }
}
