package dev.veigapunk.afv;

import android.text.InputType;
import android.view.View;
import android.widget.ArrayAdapter;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.Spinner;
import android.widget.TextView;

import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;

/** Creates a login. An empty password field means: generate one. */
final class NewScreen {
    private final MainActivity app;
    private final ListScreen list;
    private final Ui ui;
    private final List<String> vaultIds;
    private final Spinner vault;
    private final EditText title, username, password;
    private final TextView save, problem;
    private final View view;

    NewScreen(MainActivity app, ListScreen list) {
        this.app = app;
        this.list = list;
        ui = app.ui;
        vaultIds = new ArrayList<>(list.vaults.keySet());
        LinearLayout page = ui.column();
        LinearLayout top = ui.row();
        top.setPadding(ui.dp(4), ui.dp(8), ui.dp(4), 0);
        top.addView(ui.icon(R.drawable.back, "Back", app::showList));
        page.addView(top);
        LinearLayout body = ui.column();
        body.setPadding(ui.dp(20), ui.dp(4), ui.dp(20), ui.dp(24));
        body.addView(ui.title("New login", 26));
        body.addView(ui.gap(20));
        vault = new Spinner(app);
        ArrayAdapter<String> names = new ArrayAdapter<>(app, android.R.layout.simple_spinner_item, new ArrayList<>(list.vaults.values()));
        names.setDropDownViewResource(android.R.layout.simple_spinner_dropdown_item);
        vault.setAdapter(names);
        vault.setMinimumHeight(ui.dp(48));
        vault.setContentDescription("Vault");
        vault.setVisibility(vaultIds.size() > 1 ? View.VISIBLE : View.GONE);
        body.addView(vault, Ui.wide());
        title = add(body, "Title", false);
        username = add(body, "Username or email", false);
        username.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_EMAIL_ADDRESS);
        password = add(body, "Password (empty: generate one)", true);
        problem = ui.text("", 14, R.color.alert);
        problem.setVisibility(View.GONE);
        problem.setAccessibilityLiveRegion(View.ACCESSIBILITY_LIVE_REGION_POLITE);
        body.addView(problem);
        body.addView(ui.gap(16));
        save = ui.primary("Save to 1Password", this::save);
        body.addView(save, Ui.wide());
        ScrollView scroll = new ScrollView(app);
        scroll.addView(body);
        page.addView(scroll, new LinearLayout.LayoutParams(-1, 0, 1));
        view = page;
    }

    private EditText add(LinearLayout body, String hint, boolean secret) {
        EditText v = ui.field(hint, secret);
        LinearLayout.LayoutParams at = Ui.wide();
        at.topMargin = ui.dp(12);
        body.addView(secret ? ui.secret(v, "password") : v, at);
        return v;
    }

    void show() {
        if (vaultIds.isEmpty()) app.tell("No vault yet", "Give the service account a vault in 1Password first, then update.");
        else app.show(view, app::showList);
    }

    private void save() {
        String id = vaultIds.get(Math.max(vault.getSelectedItemPosition(), 0)), name = title.getText().toString().strip();
        if (name.isEmpty() || name.contains("/")) {
            problem(name.isEmpty() ? "Give it a title." : "A title cannot contain a slash here.");
            return;
        }
        // new-login also checks 1Password under the store lock, so a stale list cannot overwrite anything.
        if (list.has(id, name)) {
            problem("This vault already has “" + name + "”. Pick another title, or open that item to change it.");
            return;
        }
        String user = username.getText().toString().strip(), pass = password.getText().toString();
        String payload;
        try {
            payload = new JSONObject().put("vault", id).put("title", name)
                    .put("username", user).put("password", pass).toString();
        } catch (JSONException e) {
            app.broken(e);
            return;
        }
        problem(null);
        busy(true);
        app.core.run(payload, r -> {
            busy(false);
            if (r.ok()) {
                list.load(false);
                app.showList();
            } else if (r.code() == Core.LOGGED_OUT || r.code() == Core.BUSY || r.code() == Core.DIED || r.error().isEmpty()) {
                app.failed(r);
            } else {
                problem(r.error());
            }
        }, "new-login");
    }

    private void busy(boolean busy) {
        save.setEnabled(!busy);
        save.setAlpha(busy ? .6f : 1);
        save.setText(busy ? "Saving…" : "Save to 1Password");
    }

    private void problem(String message) {
        problem.setText(message);
        problem.setVisibility(message == null ? View.GONE : View.VISIBLE);
    }
}
