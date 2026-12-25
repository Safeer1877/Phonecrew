package com.example.crew;

import android.app.Activity;
import android.os.Bundle;
import android.text.InputType;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;

import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.util.Base64;
import java.util.Scanner;

/** The smallest useful test app: two fields, two buttons, one line of result. */
public class MainActivity extends Activity {
    private String backend;
    private EditText email;
    private EditText password;
    private TextView result;

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        // phonecrew passes the address when it starts the app.
        backend = getIntent().getStringExtra("BACKEND_URL");
        if (backend == null) {
            backend = "http://localhost:3000";
        }
        LinearLayout page = new LinearLayout(this);
        page.setOrientation(LinearLayout.VERTICAL);
        page.setPadding(48, 96, 48, 48);
        email = field(page, "Email", InputType.TYPE_TEXT_VARIATION_EMAIL_ADDRESS);
        password = field(page, "Password", InputType.TYPE_TEXT_VARIATION_PASSWORD);
        button(page, "Clock in", "clock-in");
        button(page, "Approve", "approve");
        result = new TextView(this);
        result.setText("Ready");
        page.addView(result);
        setContentView(page);
    }

    private EditText field(LinearLayout page, String name, int kind) {
        EditText field = new EditText(this);
        field.setContentDescription(name);
        field.setHint(name);
        field.setInputType(InputType.TYPE_CLASS_TEXT | kind);
        page.addView(field);
        return field;
    }

    private void button(LinearLayout page, String name, String action) {
        Button button = new Button(this);
        button.setAllCaps(false);
        button.setText(name);
        button.setOnClickListener(v -> send(action));
        page.addView(button);
    }

    private void send(String action) {
        String login = email.getText() + ":" + password.getText();
        new Thread(() -> {
            String text;
            try {
                text = post(new URL(backend + "/" + action), login);
            } catch (Exception e) {
                text = "Failed: " + e;
            }
            String shown = text;
            runOnUiThread(() -> result.setText(shown));
        }).start();
    }

    private static String post(URL url, String login) throws Exception {
        HttpURLConnection connection = (HttpURLConnection) url.openConnection();
        try {
            connection.setRequestMethod("POST");
            connection.setRequestProperty("Authorization", "Basic "
                    + Base64.getEncoder().encodeToString(login.getBytes(StandardCharsets.UTF_8)));
            boolean ok = connection.getResponseCode() < 400;
            try (InputStream in = ok ? connection.getInputStream() : connection.getErrorStream();
                    Scanner scanner = new Scanner(in, "UTF-8").useDelimiter("\\A")) {
                return scanner.hasNext() ? scanner.next() : "";
            }
        } finally {
            connection.disconnect();
        }
    }
}
