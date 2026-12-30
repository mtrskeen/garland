package io.github.mtrskeen.garland;

import android.Manifest;
import android.annotation.SuppressLint;
import android.content.Context;
import android.content.pm.PackageManager;
import android.media.AudioFormat;
import android.media.AudioRecord;
import android.media.MediaRecorder;

/**
 * Lightweight in-memory phone microphone envelope and beat detector (~18-20 Hz).
 * Never writes audio to disk and requests RECORD_AUDIO strictly on demand when
 * the user activates a phone-mic music effect.
 */
public final class MicBridge {
    public interface PermissionRequester {
        void requestMicPermission();
    }

    private final Context ctx;
    private final PermissionRequester requester;
    private final Object lock = new Object();

    private volatile NativeCore core;
    private volatile boolean running;
    private AudioRecord recorder;
    private Thread worker;

    public MicBridge(Context ctx, PermissionRequester requester) {
        this.ctx = ctx.getApplicationContext();
        this.requester = requester;
    }

    public void attachCore(NativeCore core) {
        this.core = core;
    }

    public boolean hasPermission() {
        return ctx.checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED;
    }

    @SuppressLint("MissingPermission")
    public String start() {
        if (!hasPermission()) {
            if (requester != null) {
                requester.requestMicPermission();
            }
            return "ERROR:MIC_PERMISSION_DENIED:Microphone permission required";
        }
        synchronized (lock) {
            if (running) {
                return "";
            }
            int sampleRate = 16000;
            int minBuf = AudioRecord.getMinBufferSize(
                sampleRate, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT
            );
            if (minBuf <= 0) {
                sampleRate = 8000;
                minBuf = AudioRecord.getMinBufferSize(
                    sampleRate, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT
                );
            }
            if (minBuf <= 0) {
                return "ERROR:UNSUPPORTED_CAPABILITY:AudioRecord unavailable";
            }
            int frameSamples = Math.max(256, sampleRate / 20); // ~50 ms window (~20 Hz)
            int bufBytes = Math.max(minBuf, frameSamples * 4);
            AudioRecord rec = null;
            try {
                rec = new AudioRecord(
                    MediaRecorder.AudioSource.MIC,
                    sampleRate,
                    AudioFormat.CHANNEL_IN_MONO,
                    AudioFormat.ENCODING_PCM_16BIT,
                    bufBytes
                );
                if (rec.getState() != AudioRecord.STATE_INITIALIZED) {
                    rec.release();
                    return "ERROR:UNSUPPORTED_CAPABILITY:AudioRecord failed to initialize";
                }
                rec.startRecording();
            } catch (SecurityException se) {
                if (rec != null) {
                    try { rec.release(); } catch (Exception ignored) {}
                }
                return "ERROR:MIC_PERMISSION_DENIED:" + se.getMessage();
            } catch (Exception e) {
                if (rec != null) {
                    try { rec.release(); } catch (Exception ignored) {}
                }
                return "ERROR:UNSUPPORTED_CAPABILITY:" + e.getMessage();
            }

            recorder = rec;
            running = true;
            final AudioRecord activeRec = rec;
            final int samples = frameSamples;
            worker = new Thread(() -> captureLoop(activeRec, samples), "garland-mic");
            worker.setDaemon(true);
            worker.start();
            return "";
        }
    }

    public void stop() {
        AudioRecord rec;
        Thread th;
        synchronized (lock) {
            running = false;
            rec = recorder;
            recorder = null;
            th = worker;
            worker = null;
        }
        if (rec != null) {
            try { rec.stop(); } catch (Exception ignored) {}
            try { rec.release(); } catch (Exception ignored) {}
        }
        if (th != null && th != Thread.currentThread()) {
            try { th.join(250); } catch (InterruptedException ie) { Thread.currentThread().interrupt(); }
        }
    }

    private void captureLoop(AudioRecord rec, int frameSamples) {
        final double NOISE_FLOOR_RMS = 420.0;
        short[] pcm = new short[frameSamples];
        double avgEnergy = 320.0;
        long lastBeatMs = 0;

        while (running) {
            int n;
            try {
                n = rec.read(pcm, 0, pcm.length);
            } catch (Exception e) {
                break;
            }
            if (n <= 0) {
                if (!running) break;
                continue;
            }
            double sumSq = 0.0;
            for (int i = 0; i < n; i++) {
                double v = pcm[i];
                sumSq += v * v;
            }
            double rms = Math.sqrt(sumSq / n);
            long now = System.currentTimeMillis();

            int level;
            boolean beat;
            if (rms < NOISE_FLOOR_RMS) {
                // Strict noise gate in quiet rooms so strobe stays completely dark in silence.
                level = 0;
                beat = false;
                avgEnergy = Math.max(220.0, avgEnergy * 0.92 + rms * 0.08);
            } else {
                // Adaptive moving average for beat onset detection (~120 ms refractory cooldown).
                beat = rms > Math.max(1200.0, avgEnergy * 1.65) && (now - lastBeatMs) >= 120;
                if (beat) {
                    lastBeatMs = now;
                }
                avgEnergy = Math.max(220.0, avgEnergy * 0.88 + rms * 0.12);
                double adj = rms - NOISE_FLOOR_RMS;
                level = (int) Math.round(Math.min(1.0, Math.log1p(adj / 260.0) / Math.log1p(8000.0 / 260.0)) * 1000.0);
                if (level < 0) level = 0;
                if (level > 1000) level = 1000;
            }

            NativeCore c = core;
            if (c != null && running) {
                c.nativeOnPhoneAudio(level, beat);
            }
        }
    }
}
