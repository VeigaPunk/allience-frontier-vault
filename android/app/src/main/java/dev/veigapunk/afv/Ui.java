package dev.veigapunk.afv;

import android.content.Context;
import android.content.res.ColorStateList;
import android.graphics.Typeface;
import android.graphics.drawable.Drawable;
import android.graphics.drawable.GradientDrawable;
import android.graphics.drawable.RippleDrawable;
import android.text.InputType;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.inputmethod.EditorInfo;
import android.widget.EditText;
import android.widget.ImageButton;
import android.widget.LinearLayout;
import android.widget.TextView;

/** The few building blocks every screen is made of. */
final class Ui {
    static final Typeface MEDIUM = Typeface.create("sans-serif-medium", Typeface.NORMAL);
    private final Context context;

    Ui(Context context) { this.context = context; }

    int dp(float n) { return Math.round(n * context.getResources().getDisplayMetrics().density); }

    int color(int id) { return context.getColor(id); }

    LinearLayout column() {
        LinearLayout v = new LinearLayout(context);
        v.setOrientation(LinearLayout.VERTICAL);
        return v;
    }

    LinearLayout row() {
        LinearLayout v = new LinearLayout(context);
        v.setGravity(Gravity.CENTER_VERTICAL);
        return v;
    }

    TextView text(CharSequence s, float sp, int color) {
        TextView v = new TextView(context);
        v.setText(s);
        v.setTextSize(sp);
        v.setTextColor(color(color));
        return v;
    }

    TextView title(CharSequence s, float sp) {
        TextView v = text(s, sp, R.color.ink);
        v.setTypeface(MEDIUM);
        v.setAccessibilityHeading(true);
        return v;
    }

    /** The one main action of a screen. */
    TextView primary(String label, Runnable action) {
        TextView v = action(label, action);
        v.setTextColor(color(R.color.on_key));
        v.setBackground(ripple(shape(R.color.key, 0, 14), 14));
        return v;
    }

    TextView action(String label, Runnable action) {
        TextView v = text(label, 16, R.color.ink);
        v.setTypeface(MEDIUM);
        v.setGravity(Gravity.CENTER);
        v.setMinHeight(dp(52));
        v.setPadding(dp(20), dp(8), dp(20), dp(8));
        v.setBackground(ripple(null, 14));
        v.setOnClickListener(x -> action.run());
        v.setAccessibilityDelegate(new View.AccessibilityDelegate() {
            @Override public void onInitializeAccessibilityNodeInfo(View host, android.view.accessibility.AccessibilityNodeInfo info) {
                super.onInitializeAccessibilityNodeInfo(host, info);
                info.setClassName("android.widget.Button");
            }
        });
        return v;
    }

    ImageButton icon(int drawable, String label, Runnable action) {
        ImageButton v = new ImageButton(context);
        v.setImageResource(drawable);
        v.setContentDescription(label);
        v.setBackground(ripple(null, 24));
        v.setLayoutParams(new LinearLayout.LayoutParams(dp(48), dp(48)));
        v.setOnClickListener(x -> action.run());
        return v;
    }

    EditText field(String hint, boolean secret) {
        EditText v = new EditText(context);
        v.setHint(hint);
        v.setTextSize(16);
        v.setTextColor(color(R.color.ink));
        v.setHintTextColor(color(R.color.quiet));
        v.setBackground(shape(R.color.panel, R.color.line, 14));
        v.setPadding(dp(16), dp(14), dp(16), dp(14));
        v.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
                | (secret ? InputType.TYPE_TEXT_VARIATION_PASSWORD : 0));
        v.setTypeface(Typeface.DEFAULT); // password fields start out monospaced
        v.setImeOptions(EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING | EditorInfo.IME_FLAG_NO_EXTRACT_UI | EditorInfo.IME_ACTION_DONE);
        v.setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_NO);
        v.setSaveEnabled(false);
        return v;
    }

    GradientDrawable shape(int fill, int stroke, float radius) {
        GradientDrawable d = new GradientDrawable();
        d.setColor(color(fill));
        d.setCornerRadius(dp(radius));
        if (stroke != 0) d.setStroke(dp(1), color(stroke));
        return d;
    }

    Drawable ripple(Drawable content, float radius) {
        return new RippleDrawable(ColorStateList.valueOf(color(R.color.quiet) & 0x33FFFFFF), content, shape(R.color.panel, 0, radius));
    }

    View gap(int height) {
        View v = new View(context);
        v.setLayoutParams(new LinearLayout.LayoutParams(1, dp(height)));
        return v;
    }

    static LinearLayout.LayoutParams fill() { return new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1); }

    static LinearLayout.LayoutParams wide() {
        return new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
    }
}
