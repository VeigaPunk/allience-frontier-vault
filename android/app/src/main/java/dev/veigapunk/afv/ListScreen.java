package dev.veigapunk.afv;

import android.text.Editable;
import android.text.InputType;
import android.text.TextUtils;
import android.text.TextWatcher;
import android.text.format.DateUtils;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.BaseAdapter;
import android.widget.EditText;
import android.widget.ImageButton;
import android.widget.LinearLayout;
import android.widget.ListView;
import android.widget.PopupMenu;
import android.widget.TextView;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.time.Instant;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;

/** Every item, narrowed by the search field. */
final class ListScreen {
    private static final long STALE = DateUtils.HOUR_IN_MILLIS;

    record Item(String vault, String vaultId, String title, String id, String category, List<String> sites, String text) {
        String ref() { return vaultId + "/" + id; }

        String kind() { return category.replaceAll("(?<=[a-z])(?=[A-Z])", " "); }

        /** The host of the first website, or what kind of item it is. */
        String hint() {
            if (sites.isEmpty()) return kind();
            return sites.get(0).replaceFirst("^[a-z]+://(www\\.)?", "").replaceFirst("[/?#].*$", "");
        }
    }

    final View view;
    final Map<String, String> vaults = new LinkedHashMap<>(); // ID to title
    private final MainActivity app;
    private final Ui ui;
    private final EditText search;
    private final TextView status, empty;
    private final ImageButton update;
    private final Adapter adapter = new Adapter();
    private List<Item> all = List.of(), shown = List.of();
    private boolean updating;
    private String updateError;

    ListScreen(MainActivity app) {
        this.app = app;
        ui = app.ui;
        LinearLayout page = ui.column();
        LinearLayout top = ui.row();
        top.setPadding(ui.dp(16), ui.dp(12), ui.dp(4), 0);
        search = ui.field("Search", false);
        search.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS);
        search.setSingleLine();
        search.addTextChangedListener(new TextWatcher() {
            @Override public void beforeTextChanged(CharSequence s, int a, int b, int c) { }
            @Override public void onTextChanged(CharSequence s, int a, int b, int c) { }
            @Override public void afterTextChanged(Editable s) { filter(); }
        });
        top.addView(search, Ui.fill());
        ImageButton more = ui.icon(R.drawable.more, "More", () -> { });
        more.setOnClickListener(this::menu);
        top.addView(more);
        page.addView(top);

        LinearLayout bar = ui.row();
        bar.setPadding(ui.dp(20), 0, ui.dp(4), 0);
        status = ui.text("", 14, R.color.quiet);
        status.setAccessibilityLiveRegion(View.ACCESSIBILITY_LIVE_REGION_POLITE);
        bar.addView(status, Ui.fill());
        bar.addView(ui.icon(R.drawable.add, "New login", () -> new NewScreen(app, this).show()));
        update = ui.icon(R.drawable.sync, "Update from 1Password", () -> update(false, false));
        bar.addView(update);
        page.addView(bar);

        ListView rows = new ListView(app);
        rows.setAdapter(adapter);
        rows.setDivider(null);
        rows.setClipToPadding(false);
        rows.setPadding(0, 0, 0, ui.dp(16));
        rows.setSelector(ui.ripple(null, 0));
        rows.setOnItemClickListener((l, v, at, id) -> new ItemScreen(app, shown.get(at)).show());
        page.addView(rows, new LinearLayout.LayoutParams(-1, 0, 1));
        empty = ui.text("", 16, R.color.quiet);
        empty.setGravity(Gravity.CENTER);
        empty.setPadding(ui.dp(32), 0, ui.dp(32), ui.dp(64));
        page.addView(empty, new LinearLayout.LayoutParams(-1, 0, 1));
        empty.setVisibility(View.GONE);
        rows.setEmptyView(empty);
        view = page;
    }

    private void menu(View anchor) {
        PopupMenu menu = new PopupMenu(app, anchor, Gravity.END);
        menu.getMenu().add("Lock now").setOnMenuItemClickListener(m -> { app.lock(); return true; });
        menu.getMenu().add("Fetch everything again").setEnabled(!updating).setOnMenuItemClickListener(m -> { update(false, true); return true; });
        menu.getMenu().add("Replace the token").setEnabled(!updating).setOnMenuItemClickListener(m -> { replaceToken(); return true; });
        menu.getMenu().add("Log out").setOnMenuItemClickListener(m -> { app.confirmForget(); return true; });
        menu.show();
    }

    private void replaceToken() {
        if (updating) {
            app.tell("Update in progress", "Wait for the update to finish, then try again.");
            return;
        }
        app.prompt("Replace the token", "The vaults of the new service account replace the ones here.", ui.field("ops_…", true), "Replace", token -> {
            if (!begin()) {
                app.tell("Update in progress", "Wait for the update to finish, then try again.");
                return;
            }
            app.core.run(token, r -> ended(r, false), "login");
        });
    }

    /** Reads the local store. With refresh, also asks 1Password when the copy is getting old. */
    void load(boolean refresh) {
        app.core.run("", r -> {
            if (!r.ok()) {
                app.failed(r);
                return;
            }
            try {
                JSONArray a = new JSONArray(r.out());
                List<Item> items = new ArrayList<>(a.length());
                for (int i = 0; i < a.length(); i++) items.add(item(a.getJSONObject(i)));
                all = items;
                filter();
            } catch (JSONException e) {
                app.broken(e);
            }
        }, "ls", "--json");
        app.core.run("", r -> {
            if (!r.ok()) return; // the list above reports it
            try {
                JSONObject s = new JSONObject(r.out());
                JSONArray a = s.getJSONArray("vaults");
                vaults.clear();
                for (int i = 0; i < a.length(); i++) vaults.put(a.getJSONObject(i).getString("id"), a.getJSONObject(i).getString("vault"));
                adapter.notifyDataSetChanged(); // rows name their vault when there are several
                long pulled = Instant.parse(s.getString("pulled")).toEpochMilli(), now = System.currentTimeMillis();
                if (!updating) {
                    status.setText(updateError != null ? updateError : now - pulled < DateUtils.MINUTE_IN_MILLIS ? "Up to date"
                            : "Updated " + DateUtils.getRelativeTimeSpanString(pulled, now, DateUtils.MINUTE_IN_MILLIS));
                    status.setTextColor(ui.color(updateError != null ? R.color.alert : R.color.quiet));
                }
                if (refresh && now - pulled > STALE) update(true, false);
            } catch (JSONException e) {
                app.broken(e);
            }
        }, "status", "--json");
    }

    private static Item item(JSONObject o) throws JSONException {
        List<String> sites = new ArrayList<>();
        JSONArray w = o.getJSONArray("websites"), t = o.getJSONArray("tags");
        for (int i = 0; i < w.length(); i++) sites.add(w.getString(i));
        String title = o.getString("item"), vault = o.getString("vault"), category = o.getString("category");
        String text = String.join("\n", title, vault, category, String.join("\n", sites), t.join("\n")).toLowerCase(Locale.ROOT);
        return new Item(vault, o.getString("vault_id"), title, o.getString("id"), category, sites, text);
    }

    private void filter() {
        String[] words = search.getText().toString().toLowerCase(Locale.ROOT).strip().split("\\s+");
        List<Item> found = new ArrayList<>();
        next:
        for (Item item : all) {
            for (String word : words) if (!item.text.contains(word)) continue next;
            found.add(item);
        }
        shown = found;
        empty.setText(all.isEmpty()
                ? "The service account sees no items. Add some to its vault in 1Password, then update."
                : "Nothing matches “" + search.getText().toString().strip() + "”.");
        adapter.notifyDataSetChanged();
    }

    boolean has(String vaultId, String title) {
        for (Item i : all) if (i.vaultId.equals(vaultId) && i.title.equalsIgnoreCase(title)) return true;
        return false;
    }

    /** Quiet: started by the app itself, so a failure only shows in the status line. */
    private void update(boolean quiet, boolean full) {
        if (!begin()) return;
        if (full) app.core.run("", r -> ended(r, quiet), "pull", "--full");
        else app.core.run("", r -> ended(r, quiet), "pull");
    }

    private boolean begin() {
        if (updating) return false;
        updating = true;
        updateError = null;
        update.setEnabled(false);
        update.setAlpha(.4f);
        status.setText("Updating…");
        status.setTextColor(ui.color(R.color.quiet));
        return true;
    }

    private void ended(Core.Reply r, boolean quiet) {
        updating = false;
        update.setEnabled(true);
        update.setAlpha(1);
        updateError = r.ok() || !quiet ? null
                : r.error().isEmpty() ? "Update failed. Check the network and try again." : "Update failed: " + r.error();
        load(false);
        if (r.ok() && r.out().contains("could not be read")) app.tell("Not everything came through", r.out().strip());
        if (r.ok() || quiet) return;
        app.failed(r);
    }

    private final class Adapter extends BaseAdapter {
        @Override public int getCount() { return shown.size(); }
        @Override public Object getItem(int at) { return shown.get(at); }
        @Override public long getItemId(int at) { return at; }

        @Override public View getView(int at, View old, ViewGroup parent) {
            LinearLayout row = (LinearLayout) old;
            if (row == null) {
                row = ui.row();
                row.setPadding(ui.dp(20), ui.dp(10), ui.dp(20), ui.dp(10));
                row.setMinimumHeight(ui.dp(64));
                TextView tile = ui.title("", 18);
                tile.setAccessibilityHeading(false);
                tile.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
                tile.setGravity(Gravity.CENTER);
                tile.setBackground(ui.shape(R.color.panel, R.color.line, 12));
                row.addView(tile, new LinearLayout.LayoutParams(ui.dp(44), ui.dp(44)));
                LinearLayout lines = ui.column();
                lines.setPadding(ui.dp(16), 0, 0, 0);
                for (TextView line : new TextView[]{ui.text("", 16, R.color.ink), ui.text("", 14, R.color.quiet)}) {
                    line.setSingleLine();
                    line.setEllipsize(TextUtils.TruncateAt.END);
                    lines.addView(line);
                }
                row.addView(lines, Ui.fill());
            }
            Item item = shown.get(at);
            String title = item.title.strip();
            LinearLayout lines = (LinearLayout) row.getChildAt(1);
            ((TextView) row.getChildAt(0)).setText(title.isEmpty() ? "·" : title.substring(0, title.offsetByCodePoints(0, 1)).toUpperCase(Locale.ROOT));
            ((TextView) lines.getChildAt(0)).setText(title);
            ((TextView) lines.getChildAt(1)).setText(vaults.size() > 1 ? item.hint() + " · " + item.vault : item.hint());
            return row;
        }
    }
}
