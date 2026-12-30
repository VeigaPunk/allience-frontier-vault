package dev.veigapunk.afv;

import android.graphics.Typeface;
import android.os.Handler;
import android.os.Looper;
import android.text.InputType;
import android.view.Gravity;
import android.view.Menu;
import android.view.View;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.ImageButton;
import android.widget.LinearLayout;
import android.widget.PopupMenu;
import android.widget.ScrollView;
import android.widget.TextView;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.HashSet;
import java.util.Set;

/** One item: tap a field to copy it. Secrets are fetched only when shown or copied. */
final class ItemScreen {
    private static final String DOTS = "••••••••";

    private final MainActivity app;
    private final Ui ui;
    private final Core core;
    private final ListScreen.Item item;
    private final LinearLayout fields;
    private final View view;
    private boolean saving;

    ItemScreen(MainActivity app, ListScreen.Item item) {
        this.app = app;
        this.item = item;
        ui = app.ui;
        core = app.core;
        LinearLayout page = ui.column();
        LinearLayout top = ui.row();
        top.setPadding(ui.dp(4), ui.dp(8), ui.dp(4), 0);
        top.addView(ui.icon(R.drawable.back, "Back", app::showList));
        page.addView(top);
        LinearLayout body = ui.column();
        body.setPadding(ui.dp(20), ui.dp(4), ui.dp(20), ui.dp(24));
        body.addView(ui.title(item.title(), 26));
        body.addView(ui.gap(4));
        body.addView(ui.text(item.kind() + " · " + item.vault(), 14, R.color.quiet));
        body.addView(ui.gap(20));
        fields = ui.column();
        body.addView(fields, Ui.wide());
        for (String site : item.sites()) {
            LinearLayout row = field("website", site, false);
            row.setOnClickListener(v -> app.browse(site));
            row.addView(ui.icon(R.drawable.open, "Open " + site, () -> app.browse(site)));
            body.addView(row);
        }
        ScrollView scroll = new ScrollView(app);
        scroll.addView(body);
        page.addView(scroll, new LinearLayout.LayoutParams(-1, 0, 1));
        view = page;
    }

    void show() {
        app.show(view, app::showList);
        load();
    }

    private void load() {
        core.run("", r -> {
            if (!r.ok()) {
                app.failed(r);
                return;
            }
            try {
                JSONArray a = new JSONObject(r.out()).getJSONArray("fields");
                Set<String> seen = new HashSet<>(), twice = new HashSet<>();
                for (int i = 0; i < a.length(); i++) {
                    String id = a.getJSONObject(i).getString("id");
                    if (!seen.add(id)) twice.add(id);
                }
                fields.removeAllViews();
                for (int i = 0; i < a.length(); i++) add(a.getJSONObject(i), twice);
                if (a.length() == 0) fields.addView(ui.text("This item has no fields.", 16, R.color.quiet));
            } catch (JSONException e) {
                app.broken(e);
            }
        }, "show", item.ref(), "--json");
    }

    private void add(JSONObject f, Set<String> twice) throws JSONException {
        String id = f.getString("id"), section = f.optString("section"), name = f.getString("field"), type = f.getString("type");
        String ref = item.ref() + (twice.contains(id) && !section.isEmpty() ? "/" + section : "") + "/" + id;
        String label = name.isEmpty() ? type : name;
        boolean hidden = f.isNull("value");
        if (type.equals("Totp")) {
            fields.addView(new Code(ref, label, f.optInt("period", 30)).row);
            return;
        }
        LinearLayout row = field(label, hidden ? DOTS : f.getString("value"), hidden);
        TextView value = (TextView) ((LinearLayout) row.getChildAt(0)).getChildAt(1);
        row.setOnClickListener(v -> fetch(ref, secret -> app.clip.copy(label, secret, hidden)));
        if (hidden) {
            ImageButton eye = ui.icon(R.drawable.show, "Show " + label, () -> { });
            eye.setOnClickListener(v -> {
                if (value.getTag() != null) {
                    value.setTag(null);
                    value.setText(DOTS);
                    eye.setImageResource(R.drawable.show);
                    eye.setContentDescription("Show " + label);
                } else {
                    fetch(ref, secret -> {
                        value.setTag(true);
                        value.setText(secret);
                        eye.setImageResource(R.drawable.hide);
                        eye.setContentDescription("Hide " + label);
                    });
                }
            });
            row.addView(eye);
        }
        if (!type.equals("Notes")) row.addView(edit(ref, label, type.equals("Concealed")));
        fields.addView(row);
    }

    private LinearLayout field(String label, String value, boolean secret) {
        LinearLayout row = ui.row();
        row.setMinimumHeight(ui.dp(68));
        row.setPadding(ui.dp(16), ui.dp(8), ui.dp(4), ui.dp(8));
        row.setBackground(ui.ripple(ui.shape(R.color.panel, 0, 14), 14));
        LinearLayout.LayoutParams at = Ui.wide();
        at.bottomMargin = ui.dp(8);
        row.setLayoutParams(at);
        LinearLayout lines = ui.column();
        lines.addView(ui.text(label, 13, R.color.quiet));
        TextView v = ui.text(value, 16, R.color.ink);
        if (secret) v.setTypeface(Typeface.MONOSPACE);
        lines.addView(v);
        row.addView(lines, Ui.fill());
        return row;
    }

    private void fetch(String ref, MainActivity.Typed then) {
        core.run("", r -> {
            if (r.ok()) then.with(r.out().substring(0, r.out().length() - 1)); // the newline of `get`
            else app.failed(r);
        }, "get", ref);
    }

    private ImageButton edit(String ref, String label, boolean generated) {
        ImageButton more = ui.icon(R.drawable.more, "Change " + label, () -> { });
        more.setOnClickListener(anchor -> {
            if (saving) return;
            PopupMenu popup = new PopupMenu(app, anchor, Gravity.END);
            Menu menu = popup.getMenu();
            menu.add("Replace").setOnMenuItemClickListener(m -> {
                app.prompt("Replace " + label, "This changes the item in 1Password.", ui.field("New value", generated), "Replace", value -> {
                    if (value.isEmpty()) app.tell("No value entered", "Type a new value, or choose Cancel to keep the current one.");
                    else set(value, "set", ref);
                });
                return true;
            });
            if (generated) menu.add("Generate a new one").setOnMenuItemClickListener(m -> {
                EditText length = ui.field("Length", false);
                length.setInputType(InputType.TYPE_CLASS_NUMBER);
                length.setText("32");
                app.prompt("Generate a new " + label, "This replaces it in 1Password. Change it on the website too. Length, 8 to 128:",
                        length, "Generate", n -> set("", "set", ref, "--rotate", "--length=" + n));
                return true;
            });
            popup.show();
        });
        return more;
    }

    private void set(String stdin, String... args) {
        if (saving) return;
        saving = true;
        fields.setAlpha(.5f);
        core.run(stdin, r -> {
            saving = false;
            fields.setAlpha(1);
            if (r.ok()) load();
            else app.failed(r);
        }, args);
    }

    /** A one-time password: the current code, and a bar that empties until the next one. */
    private final class Code implements View.OnAttachStateChangeListener, Runnable {
        final LinearLayout row = ui.column();
        private final Handler main = new Handler(Looper.getMainLooper());
        private final TextView digits = ui.text("", 30, R.color.ink);
        private final View left = new View(app);
        private final String ref;
        private final int period;
        private long shown = -1;
        private String code = "";

        Code(String ref, String label, int period) {
            this.ref = ref;
            this.period = Math.max(period, 1);
            row.setPadding(ui.dp(16), ui.dp(12), ui.dp(16), ui.dp(14));
            row.setBackground(ui.ripple(ui.shape(R.color.panel, 0, 14), 14));
            LinearLayout.LayoutParams at = Ui.wide();
            at.bottomMargin = ui.dp(8);
            row.setLayoutParams(at);
            row.addView(ui.text(label, 13, R.color.quiet));
            digits.setTypeface(Typeface.MONOSPACE);
            row.addView(digits);
            row.addView(ui.gap(6));
            FrameLayout track = new FrameLayout(app);
            track.setBackground(ui.shape(R.color.line, 0, 2));
            left.setBackground(ui.shape(R.color.key, 0, 2));
            left.setPivotX(0);
            track.addView(left);
            row.addView(track, new LinearLayout.LayoutParams(-1, ui.dp(4)));
            row.setOnClickListener(v -> { if (!code.isEmpty()) app.clip.copy(label, code, true); });
            row.addOnAttachStateChangeListener(this);
        }

        @Override public void onViewAttachedToWindow(View v) { run(); }
        @Override public void onViewDetachedFromWindow(View v) { main.removeCallbacks(this); }

        @Override public void run() {
            long now = System.currentTimeMillis(), span = period * 1000L;
            left.setScaleX(1 - (now % span) / (float) span);
            if (now / span != shown) {
                shown = now / span;
                core.run("", r -> {
                    code = r.ok() ? r.out().strip() : "";
                    int half = code.length() / 2;
                    digits.setText(r.ok() ? code.substring(0, half) + " " + code.substring(half) : "no code");
                    digits.setContentDescription(String.join(" ", code.split("")));
                }, "get", ref);
            }
            main.postDelayed(this, 1000 - now % 1000);
        }
    }
}
