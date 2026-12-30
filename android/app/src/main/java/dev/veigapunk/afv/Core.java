package dev.veigapunk.afv;

import android.content.Context;
import android.os.Handler;
import android.os.Looper;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.io.BufferedReader;
import java.io.File;
import java.io.IOException;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.util.HashMap;
import java.util.Map;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * The afv program, running as `afv bridge` while the app is unlocked. Everything decrypted
 * lives in that process, so {@link #close} is what locks the vault. Use from the main thread;
 * replies arrive there too, and none arrive after close.
 */
final class Core {
    static final int LOGGED_OUT = 3, BUSY = 75, DIED = -1;

    record Reply(int code, String out, String error) {
        boolean ok() { return code == 0; }
    }

    interface Then { void with(Reply reply); }

    private final Process process;
    private final ExecutorService writer = Executors.newSingleThreadExecutor();
    private final Handler main = new Handler(Looper.getMainLooper());
    private final Map<Integer, Then> waiting = new HashMap<>();
    private int next;
    private boolean closed;

    Core(Context context, String key, Runnable onDeath) throws IOException {
        String home = context.getFilesDir().getPath();
        ProcessBuilder builder = new ProcessBuilder(context.getApplicationInfo().nativeLibraryDir + "/libafv.so", "bridge")
                .redirectError(new File("/dev/null"));
        builder.environment().putAll(Map.of("HOME", home, "XDG_DATA_HOME", home, "XDG_CONFIG_HOME", home,
                "TMPDIR", context.getCacheDir().getPath()));
        process = builder.start();
        send("{\"key\":\"" + key + "\"}\n");
        new Thread(() -> {
            try (BufferedReader in = new BufferedReader(new InputStreamReader(process.getInputStream(), StandardCharsets.UTF_8))) {
                for (String line; (line = in.readLine()) != null; ) {
                    JSONObject r = new JSONObject(line);
                    main.post(() -> answer(r.optInt("id"), new Reply(r.optInt("code"), r.optString("out"), tidy(r.optString("err")))));
                }
            } catch (IOException | JSONException ignored) {
                // the process is gone or unusable: either way it ends here
            }
            main.post(() -> {
                if (closed) return;
                Map<Integer, Then> lost = new HashMap<>(waiting);
                waiting.clear();
                for (Then then : lost.values()) then.with(new Reply(DIED, "", "afv stopped unexpectedly. Unlock and try again."));
                if (!closed) onDeath.run();
            });
        }, "afv-reader").start();
    }

    void run(String stdin, Then then, String... args) {
        if (closed) return;
        int id = next++;
        waiting.put(id, then);
        try {
            send(new JSONObject().put("id", id).put("args", new JSONArray(args)).put("stdin", stdin) + "\n");
        } catch (JSONException e) {
            throw new IllegalStateException(e);
        }
    }

    void close() {
        closed = true;
        waiting.clear();
        writer.shutdownNow();
        process.destroyForcibly();
    }

    private void answer(int id, Reply reply) {
        Then then = waiting.remove(id);
        if (then != null && !closed) then.with(reply);
    }

    private void send(String line) {
        writer.execute(() -> {
            try {
                OutputStream out = process.getOutputStream();
                out.write(line.getBytes(StandardCharsets.UTF_8));
                out.flush();
            } catch (IOException ignored) {
                // the reader sees the end of the process and reports it
            }
        });
    }

    /** Error messages are written for a terminal; drop the prefix and the advice to run commands. */
    private static String tidy(String error) {
        if (error.contains("dial tcp") || error.contains("i/o timeout")) return "1Password cannot be reached. Check the network and try again.";
        return error.strip().replaceFirst("^afv: ", "").replaceAll("; (if it is new, )?run: afv .*$", "");
    }
}
