package dev.veigapunk.afv;

import android.content.ClipData;
import android.content.ClipDescription;
import android.content.ClipboardManager;
import android.content.Context;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.os.PersistableBundle;
import android.os.SystemClock;
import android.widget.Toast;

/** Copies values and takes secrets back from the clipboard after a minute. */
final class Clip {
    private static final String LABEL = "afv secret";
    private static final long KEEP = 60_000;

    private final Context context;
    private final ClipboardManager clipboard;
    private final Handler main = new Handler(Looper.getMainLooper());
    private long expires;

    Clip(Context context) {
        this.context = context.getApplicationContext();
        clipboard = context.getSystemService(ClipboardManager.class);
    }

    void copy(String what, String value, boolean secret) {
        ClipData data = ClipData.newPlainText(secret ? LABEL : what, value);
        if (secret) {
            PersistableBundle extras = new PersistableBundle();
            extras.putBoolean("android.content.extra.IS_SENSITIVE", true);
            data.getDescription().setExtras(extras);
        }
        clipboard.setPrimaryClip(data);
        main.removeCallbacksAndMessages(null);
        expires = 0;
        if (secret) {
            expires = SystemClock.elapsedRealtime() + KEEP;
            main.postDelayed(this::expire, KEEP);
        }
        if (Build.VERSION.SDK_INT < 33 || secret)
            Toast.makeText(context, secret ? what + " copied for one minute" : what + " copied", Toast.LENGTH_SHORT).show();
    }

    /** In the background Android hides what the clipboard holds, so a late timer leaves it alone. */
    private void expire() {
        if (expires != 0 && SystemClock.elapsedRealtime() < expires + 5_000) clear();
    }

    /** Called when the app has focus and can see whether the clipboard still holds its secret. */
    void focused() {
        if (expires == 0 || SystemClock.elapsedRealtime() < expires) return;
        ClipDescription now = clipboard.getPrimaryClipDescription();
        if (now != null && LABEL.contentEquals(String.valueOf(now.getLabel()))) clear();
        expires = 0;
    }

    private void clear() {
        clipboard.clearPrimaryClip();
        expires = 0;
    }
}
