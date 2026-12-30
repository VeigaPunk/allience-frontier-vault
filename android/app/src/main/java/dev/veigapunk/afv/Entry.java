package dev.veigapunk.afv;

import android.graphics.Paint;
import android.view.Gravity;
import android.view.View;
import android.widget.EditText;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

/** The two screens outside the vault: connect and unlock. */
final class Entry {
    private final MainActivity app;
    private final Ui ui;
    private TextView connect, problem;
    private EditText token;

    Entry(MainActivity app) {
        this.app = app;
        ui = app.ui;
    }

    View login() {
        LinearLayout page = ui.column();
        page.setPadding(ui.dp(24), ui.dp(40), ui.dp(24), ui.dp(24));
        page.addView(mark(), new LinearLayout.LayoutParams(ui.dp(64), ui.dp(64)));
        page.addView(ui.gap(24));
        page.addView(ui.title("Connect 1Password", 28));
        page.addView(ui.gap(8));
        page.addView(ui.text("You do this once. After that, your passwords open from this phone, also without a network.", 16, R.color.quiet));
        page.addView(ui.gap(28));
        step(page, "1", "Put the items you want here in a vault you made. A service account cannot open the Personal vault.");
        step(page, "2", "On 1password.com, open Developer, create a service account and give it that vault.");
        step(page, "3", "Copy its token, which starts with ops_, and paste it here.");
        TextView site = ui.action("Open 1password.com", () -> app.browse("https://my.1password.com/developer-tools"));
        site.setPadding(ui.dp(28), 0, ui.dp(16), 0);
        site.setPaintFlags(site.getPaintFlags() | Paint.UNDERLINE_TEXT_FLAG);
        page.addView(site, new LinearLayout.LayoutParams(-2, -2));
        page.addView(ui.gap(16));
        token = ui.field("Service account token", true);
        token.setOnEditorActionListener((v, a, e) -> { submit(); return true; });
        page.addView(token, Ui.wide());
        problem = ui.text("", 14, R.color.alert);
        problem.setPadding(ui.dp(4), ui.dp(8), 0, 0);
        problem.setVisibility(View.GONE);
        problem.setAccessibilityLiveRegion(View.ACCESSIBILITY_LIVE_REGION_POLITE);
        page.addView(problem);
        page.addView(ui.gap(12));
        connect = ui.primary("Connect", this::submit);
        page.addView(connect, Ui.wide());
        ScrollView scroll = new ScrollView(app);
        scroll.setFillViewport(true);
        scroll.addView(page);
        return scroll;
    }

    private void step(LinearLayout page, String n, String what) {
        LinearLayout row = ui.row();
        row.setGravity(Gravity.TOP);
        TextView number = ui.title(n, 16);
        number.setAccessibilityHeading(false);
        row.addView(number, new LinearLayout.LayoutParams(ui.dp(28), -2));
        row.addView(ui.text(what, 16, R.color.ink), Ui.fill());
        page.addView(row);
        page.addView(ui.gap(12));
    }

    private void submit() {
        String value = token.getText().toString().strip();
        if (!value.startsWith("ops_")) {
            problem(value.isEmpty() ? "Paste the token first." : "A service account token starts with ops_.");
            return;
        }
        problem(null);
        app.login(value, this);
    }

    void busy(boolean busy) {
        connect.setEnabled(!busy);
        connect.setAlpha(busy ? .6f : 1);
        connect.setText(busy ? "Fetching your vaults…" : "Connect");
        token.setEnabled(!busy);
        if (!busy) token.requestFocus();
    }

    void problem(String message) {
        problem.setText(message);
        problem.setVisibility(message == null ? View.GONE : View.VISIBLE);
    }

    View locked() {
        LinearLayout page = ui.column();
        page.addView(new View(app), new LinearLayout.LayoutParams(1, 0, 1f));
        ImageView mark = mark();
        mark.setContentDescription("afv is locked");
        LinearLayout.LayoutParams markAt = new LinearLayout.LayoutParams(ui.dp(120), ui.dp(120));
        markAt.gravity = Gravity.CENTER_HORIZONTAL;
        page.addView(mark, markAt);
        page.addView(new View(app), new LinearLayout.LayoutParams(1, 0, 1f));
        TextView unlock = ui.primary("Unlock", app::unlock);
        LinearLayout foot = ui.column();
        foot.setPadding(ui.dp(24), 0, ui.dp(24), ui.dp(16));
        foot.addView(unlock, Ui.wide());
        foot.addView(ui.gap(4));
        foot.addView(ui.action("Log out", app::confirmForget), Ui.wide());
        page.addView(foot, Ui.wide());
        return page;
    }

    private ImageView mark() {
        ImageView v = new ImageView(app);
        v.setImageResource(R.drawable.mark);
        return v;
    }
}
