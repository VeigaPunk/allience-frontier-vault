package dev.veigapunk.afv;

import android.annotation.SuppressLint;
import android.app.Activity;
import android.app.AlertDialog;
import android.app.KeyguardManager;
import android.content.ActivityNotFoundException;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.graphics.Insets;
import android.hardware.biometrics.BiometricManager;
import android.hardware.biometrics.BiometricPrompt;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.CancellationSignal;
import android.os.Handler;
import android.os.Looper;
import android.os.SystemClock;
import android.provider.Settings;
import android.security.keystore.KeyPermanentlyInvalidatedException;
import android.text.InputType;
import android.view.View;
import android.view.WindowInsets;
import android.view.WindowManager;
import android.view.inputmethod.InputMethodManager;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.TextView;
import android.window.OnBackInvokedCallback;
import android.window.OnBackInvokedDispatcher;

import org.json.JSONException;

import java.io.IOException;
import java.security.GeneralSecurityException;
import java.security.SecureRandom;
import java.util.Arrays;

import javax.crypto.Cipher;

/** Holds the lock and shows one screen at a time. */
public final class MainActivity extends Activity {
    private static final long GRACE = 60_000; // time in another app before the vault locks

    interface Opened { void with(Cipher cipher) throws GeneralSecurityException, IOException; }

    Ui ui;
    Clip clip;
    Core core; // null: locked

    private final Handler main = new Handler(Looper.getMainLooper());
    private FrameLayout root;
    private KeyBox box;
    private ListScreen list;
    private Runnable back; // null: back leaves the app
    private OnBackInvokedCallback backCallback;
    private AlertDialog dialog;
    private long stoppedAt;

    private final BroadcastReceiver screenOff = new BroadcastReceiver() {
        @Override public void onReceive(Context context, Intent intent) { lock(); }
    };

    @Override protected void onCreate(Bundle state) {
        super.onCreate(state);
        if (!BuildConfig.DEBUG) getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        getWindow().setDecorFitsSystemWindows(false);
        ui = new Ui(this);
        clip = new Clip(this);
        box = new KeyBox(this);
        root = new FrameLayout(this);
        root.setOnApplyWindowInsetsListener((v, all) -> {
            Insets in = all.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout() | WindowInsets.Type.ime());
            v.setPadding(in.left, in.top, in.right, in.bottom);
            return WindowInsets.CONSUMED;
        });
        setContentView(root);
        registerReceiver(screenOff, new IntentFilter(Intent.ACTION_SCREEN_OFF));
        start();
    }

    @Override protected void onStart() {
        super.onStart();
        main.removeCallbacks(lock);
        if (stoppedAt != 0 && SystemClock.elapsedRealtime() - stoppedAt >= GRACE) lock();
        stoppedAt = 0;
    }

    @Override protected void onStop() {
        super.onStop();
        stoppedAt = SystemClock.elapsedRealtime();
        main.postDelayed(lock, GRACE);
    }

    @Override protected void onDestroy() {
        unregisterReceiver(screenOff);
        main.removeCallbacksAndMessages(null);
        if (dialog != null) dialog.dismiss();
        if (core != null) core.close();
        core = null;
        super.onDestroy();
    }

    @Override public void onWindowFocusChanged(boolean focused) {
        super.onWindowFocusChanged(focused);
        if (focused) clip.focused();
    }

    // Screens

    private void start() {
        if (box.exists()) {
            show(new Entry(this).locked(), null);
            root.post(this::unlock);
        } else {
            show(new Entry(this).login(), null);
        }
    }

    void show(View screen, Runnable back) {
        getSystemService(InputMethodManager.class).hideSoftInputFromWindow(root.getWindowToken(), 0);
        root.removeAllViews();
        root.addView(screen, new FrameLayout.LayoutParams(-1, -1));
        root.requestApplyInsets();
        this.back = back;
        if (Build.VERSION.SDK_INT < 33) return;
        OnBackInvokedDispatcher dispatcher = getOnBackInvokedDispatcher();
        if (backCallback != null) dispatcher.unregisterOnBackInvokedCallback(backCallback);
        backCallback = back == null ? null : back::run;
        if (backCallback != null) dispatcher.registerOnBackInvokedCallback(OnBackInvokedDispatcher.PRIORITY_DEFAULT, backCallback);
    }

    @SuppressLint("GestureBackNavigation") // Android 13 and newer use the dispatcher above
    @Override public void onBackPressed() {
        if (back != null) back.run();
        else super.onBackPressed();
    }

    void showList() { show(list.view, null); }

    // Lock

    final Runnable lock = this::lock;

    void lock() {
        if (core == null) return;
        core.close();
        core = null;
        list = null;
        if (dialog != null) dialog.dismiss();
        if (box.exists()) show(new Entry(this).locked(), null);
        else show(new Entry(this).login(), null);
    }

    private void died() {
        lock();
        tell("afv stopped unexpectedly", "Unlock and try again.");
    }

    void unlock() {
        if (core != null || !alive()) return;
        Cipher cipher;
        try {
            cipher = box.opener();
        } catch (KeyPermanentlyInvalidatedException e) {
            forget("The screen lock of this phone was removed, and the key went with it. Connect again to go on.");
            return;
        } catch (GeneralSecurityException | IOException e) {
            tell("The key could not be read", String.valueOf(e.getMessage()));
            return;
        }
        authenticate("Unlock afv", cipher, c -> {
            open(box.open(c));
            list = new ListScreen(this);
            showList();
            list.load(true);
        });
    }

    private boolean alive() { return !isFinishing() && !isDestroyed(); }

    private void open(byte[] key) throws IOException {
        StringBuilder hex = new StringBuilder(64);
        for (byte b : key) hex.append(Character.forDigit(b >> 4 & 15, 16)).append(Character.forDigit(b & 15, 16));
        Arrays.fill(key, (byte) 0);
        core = new Core(this, hex.toString(), this::died);
    }

    /** First login: make a key, seal it behind the screen lock, then let afv fetch the vaults. */
    void login(String token, Entry entry) {
        if (!getSystemService(KeyguardManager.class).isDeviceSecure()) {
            ask("Set a screen lock first", "afv protects your passwords with this phone's fingerprint, face or screen lock.", "Open settings",
                    () -> open(new Intent(Settings.ACTION_SECURITY_SETTINGS)));
            return;
        }
        Cipher cipher;
        try {
            cipher = box.sealer();
        } catch (GeneralSecurityException e) {
            tell("This phone could not make a key", String.valueOf(e.getMessage()));
            return;
        }
        authenticate("Protect your vault", cipher, c -> {
            byte[] key = new byte[32];
            new SecureRandom().nextBytes(key);
            box.seal(c, key);
            open(key);
            entry.busy(true);
            core.run(token, r -> {
                if (r.ok()) {
                    list = new ListScreen(this);
                    showList();
                    list.load(false);
                    return;
                }
                core.close();
                core = null;
                box.forget();
                entry.busy(false);
                entry.problem(r.error());
            }, "login");
        });
    }

    private void authenticate(String title, Cipher cipher, Opened then) {
        new BiometricPrompt.Builder(this)
                .setTitle(title)
                .setAllowedAuthenticators(BiometricManager.Authenticators.BIOMETRIC_STRONG | BiometricManager.Authenticators.DEVICE_CREDENTIAL)
                .build()
                .authenticate(new BiometricPrompt.CryptoObject(cipher), new CancellationSignal(), getMainExecutor(),
                        new BiometricPrompt.AuthenticationCallback() {
                            @Override public void onAuthenticationSucceeded(BiometricPrompt.AuthenticationResult result) {
                                if (core != null || !alive()) return;
                                try {
                                    then.with(result.getCryptoObject().getCipher());
                                } catch (GeneralSecurityException | IOException e) {
                                    tell("The vault did not open", String.valueOf(e.getMessage()));
                                }
                            }

                            @Override public void onAuthenticationError(int code, CharSequence message) {
                                if (code != BiometricPrompt.BIOMETRIC_ERROR_USER_CANCELED && code != BiometricPrompt.BIOMETRIC_ERROR_CANCELED
                                        && alive()) tell("Not unlocked", message.toString());
                            }
                        });
    }

    void confirmForget() {
        ask("Log out?", "This deletes the token and every password afv keeps on this phone. 1Password is not changed.\n\n"
                + "To end the access of the token itself, revoke the service account on 1password.com.", "Log out", () -> forget(null));
    }

    private void forget(String why) {
        if (core != null) core.close();
        core = null;
        list = null;
        box.forget();
        show(new Entry(this).login(), null);
        if (why != null) tell("Connect again", why);
    }

    // Shared by the screens

    /** Explains a failed command. */
    void failed(Core.Reply r) {
        if (r.code() == Core.DIED) return; // died() explains the lock once; per-request dialogs would be dismissed
        if (r.code() == Core.LOGGED_OUT) forget("afv holds no login on this phone any more.");
        else if (r.code() == Core.BUSY) tell("afv is busy", "Another change is being saved. Try again in a moment.");
        else tell("That did not work", r.error());
    }

    void broken(JSONException e) { tell("afv sent something unexpected", String.valueOf(e.getMessage())); }

    void tell(String title, String message) {
        present(new AlertDialog.Builder(this).setTitle(title).setMessage(message).setPositiveButton("OK", null).create());
    }

    void ask(String title, String message, String yes, Runnable action) {
        present(new AlertDialog.Builder(this).setTitle(title).setMessage(message)
                .setPositiveButton(yes, (d, w) -> action.run()).setNegativeButton("Cancel", null).create());
    }

    interface Typed { void with(String value); }

    void prompt(String title, String message, EditText field, String yes, Typed then) {
        FrameLayout frame = new FrameLayout(this);
        frame.setPadding(ui.dp(24), ui.dp(12), ui.dp(24), 0);
        if ((field.getInputType() & InputType.TYPE_MASK_VARIATION) == InputType.TYPE_TEXT_VARIATION_PASSWORD) {
            frame.addView(ui.secret(field, "value"), new FrameLayout.LayoutParams(-1, -2));
        } else {
            frame.addView(field);
        }
        AlertDialog d = new AlertDialog.Builder(this).setTitle(title).setMessage(message).setView(frame)
                .setPositiveButton(yes, (x, w) -> then.with(field.getText().toString())).setNegativeButton("Cancel", null).create();
        d.getWindow().setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_STATE_VISIBLE);
        present(d);
        field.requestFocus();
    }

    private void present(AlertDialog d) {
        if (dialog != null) dialog.dismiss();
        dialog = d;
        if (!BuildConfig.DEBUG) d.getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        d.show();
        TextView message = d.findViewById(android.R.id.message);
        if (message != null) message.setTextColor(ui.color(R.color.quiet));
    }

    void browse(String url) { open(new Intent(Intent.ACTION_VIEW, Uri.parse(url.contains("://") ? url : "https://" + url))); }

    private void open(Intent intent) {
        try {
            startActivity(intent);
        } catch (ActivityNotFoundException e) {
            tell("Nothing can open this", String.valueOf(intent.getDataString()));
        }
    }
}
