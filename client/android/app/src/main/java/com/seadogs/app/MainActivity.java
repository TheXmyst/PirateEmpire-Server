package com.seadogs.app;

import android.app.Activity;
import android.app.AlertDialog;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.content.Context;
import android.content.Intent;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.media.AudioManager;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.provider.Settings;
import android.text.Editable;
import android.text.InputType;
import android.text.TextWatcher;
import android.util.TypedValue;
import android.view.Gravity;
import android.view.KeyEvent;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowManager;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.InputMethodManager;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.core.app.NotificationManagerCompat;
import androidx.core.content.FileProvider;

import com.google.firebase.FirebaseApp;
import com.google.firebase.FirebaseOptions;
import com.google.firebase.messaging.FirebaseMessaging;

import java.io.File;

import go.Seq;

import com.seadogs.mobile.Host;
import com.seadogs.mobile.Mobile;

// L'écran unique de l'appli : le jeu en plein écran, en paysage, plus une
// barre de saisie (en haut) qui apparaît quand on touche un champ de texte.
//
// Le jeu lui-même est en Go (client/internal/game) ; il appelle cette classe
// à travers l'interface Host (clavier, installeur des mises à jour).
public class MainActivity extends Activity implements Host {
    private SeaDogsView gameView;
    private LinearLayout kbdBar;
    private TextView kbdLabel;
    private EditText kbdInput;
    private boolean settingText; // le texte vient du jeu : ne pas le renvoyer

    private static final int GOLD = Color.rgb(233, 190, 92);
    private static final int WOOD = Color.rgb(43, 26, 14);

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        // Indispensable : donne au jeu (Go) l'accès à Android. Sans ça, le
        // jeu ne connaît pas la densité de l'écran et calcule une taille
        // infinie (plantage « width at NewImage must be positive but 0 »).
        Seq.setContext(getApplicationContext());
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        // Les boutons de volume règlent le son du jeu.
        setVolumeControlStream(AudioManager.STREAM_MUSIC);

        // Canaux de notifications (un par famille, réglables dans Android).
        createNotificationChannels();

        // Donne au jeu l'hôte et les dossiers de l'appli AVANT qu'il démarre.
        Mobile.start(this, getFilesDir().getAbsolutePath(), getCacheDir().getAbsolutePath());

        FrameLayout root = new FrameLayout(this);
        root.setBackgroundColor(Color.BLACK);
        gameView = new SeaDogsView(this);
        root.addView(gameView, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        root.addView(buildKeyboardBar(), new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.TOP));
        setContentView(root);
        gameView.setFocusable(true);
        gameView.setFocusableInTouchMode(true);
        gameView.requestFocus();
        hideSystemBars();
    }

    @Override
    protected void onPause() {
        super.onPause();
        gameView.suspendGame(); // coupe aussi la musique
    }

    @Override
    protected void onResume() {
        super.onResume();
        gameView.resumeGame();
        hideSystemBars();
    }

    @Override
    public void onWindowFocusChanged(boolean hasFocus) {
        super.onWindowFocusChanged(hasFocus);
        if (hasFocus) {
            hideSystemBars();
        }
    }

    // Plein écran « immersif » : barres d'Android cachées, elles réapparaissent
    // un instant si on glisse depuis le bord.
    @SuppressWarnings("deprecation")
    private void hideSystemBars() {
        getWindow().getDecorView().setSystemUiVisibility(
                View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY
                        | View.SYSTEM_UI_FLAG_FULLSCREEN
                        | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION
                        | View.SYSTEM_UI_FLAG_LAYOUT_STABLE
                        | View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION
                        | View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN);
    }

    // Bouton (ou geste) retour : le jeu le reçoit comme Échap (fermer la
    // fenêtre ouverte), au lieu de quitter l'appli.
    @Override
    public boolean dispatchKeyEvent(KeyEvent event) {
        if (event.getKeyCode() == KeyEvent.KEYCODE_BACK) {
            if (event.getAction() == KeyEvent.ACTION_UP) {
                Mobile.back();
            }
            return true;
        }
        switch (event.getKeyCode()) {
            case KeyEvent.KEYCODE_VOLUME_UP:
            case KeyEvent.KEYCODE_VOLUME_DOWN:
            case KeyEvent.KEYCODE_VOLUME_MUTE:
                // La vue du jeu garde toutes les touches pour elle : les
                // boutons de volume sont laissés à Android.
                return false;
        }
        return super.dispatchKeyEvent(event);
    }

    // ---------- Barre de saisie (clavier du téléphone) ----------

    private int dp(float v) {
        return (int) TypedValue.applyDimension(TypedValue.COMPLEX_UNIT_DIP, v, getResources().getDisplayMetrics());
    }

    private View buildKeyboardBar() {
        kbdBar = new LinearLayout(this);
        kbdBar.setOrientation(LinearLayout.HORIZONTAL);
        kbdBar.setGravity(Gravity.CENTER_VERTICAL);
        kbdBar.setPadding(dp(12), dp(6), dp(8), dp(6));
        GradientDrawable bg = new GradientDrawable();
        bg.setColor(WOOD);
        bg.setStroke(dp(2), GOLD);
        kbdBar.setBackground(bg);
        kbdBar.setVisibility(View.GONE);

        kbdLabel = new TextView(this);
        kbdLabel.setTextColor(GOLD);
        kbdLabel.setTypeface(Typeface.DEFAULT_BOLD);
        kbdLabel.setTextSize(TypedValue.COMPLEX_UNIT_SP, 15);
        kbdLabel.setPadding(0, 0, dp(10), 0);
        kbdBar.addView(kbdLabel);

        kbdInput = new EditText(this);
        kbdInput.setTextColor(Color.WHITE);
        kbdInput.setHintTextColor(Color.GRAY);
        kbdInput.setSingleLine(true);
        kbdInput.setTextSize(TypedValue.COMPLEX_UNIT_SP, 16);
        kbdInput.setBackgroundColor(Color.rgb(20, 13, 7));
        kbdInput.setPadding(dp(10), dp(6), dp(10), dp(6));
        kbdInput.addTextChangedListener(new TextWatcher() {
            @Override public void beforeTextChanged(CharSequence s, int a, int b, int c) {}
            @Override public void onTextChanged(CharSequence s, int a, int b, int c) {}
            @Override public void afterTextChanged(Editable s) {
                if (!settingText) {
                    Mobile.keyboardText(s.toString());
                }
            }
        });
        kbdInput.setOnEditorActionListener((v, actionId, event) -> {
            if (event == null || event.getAction() == KeyEvent.ACTION_DOWN) {
                Mobile.keyboardEnter();
            }
            return true;
        });
        kbdBar.addView(kbdInput, new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f));

        Button ok = new Button(this);
        ok.setText("OK");
        ok.setTextColor(WOOD);
        ok.setTypeface(Typeface.DEFAULT_BOLD);
        GradientDrawable okBg = new GradientDrawable();
        okBg.setColor(GOLD);
        okBg.setCornerRadius(dp(8));
        ok.setBackground(okBg);
        ok.setOnClickListener(v -> {
            closeBar();
            Mobile.keyboardClosed();
        });
        LinearLayout.LayoutParams okLp = new LinearLayout.LayoutParams(dp(64), dp(40));
        okLp.leftMargin = dp(8);
        kbdBar.addView(ok, okLp);
        return kbdBar;
    }

    private void closeBar() {
        InputMethodManager imm = (InputMethodManager) getSystemService(Context.INPUT_METHOD_SERVICE);
        imm.hideSoftInputFromWindow(kbdInput.getWindowToken(), 0);
        kbdInput.clearFocus();
        kbdBar.setVisibility(View.GONE);
        gameView.requestFocus();
        hideSystemBars();
    }

    // Appelé par le jeu (Go) : ouvre la barre et le clavier du téléphone.
    @Override
    public void showKeyboard(String label, String value, boolean password, boolean numeric, boolean hasNext) {
        runOnUiThread(() -> {
            kbdLabel.setText(label);
            int type = numeric ? InputType.TYPE_CLASS_NUMBER : InputType.TYPE_CLASS_TEXT;
            if (password) {
                type = InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_PASSWORD;
            } else if (!numeric) {
                type |= InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS;
            }
            kbdInput.setInputType(type);
            kbdInput.setImeOptions((hasNext ? EditorInfo.IME_ACTION_NEXT : EditorInfo.IME_ACTION_DONE)
                    | EditorInfo.IME_FLAG_NO_EXTRACT_UI | EditorInfo.IME_FLAG_NO_FULLSCREEN);
            settingText = true;
            kbdInput.setText(value);
            kbdInput.setSelection(kbdInput.getText().length());
            settingText = false;
            kbdBar.setVisibility(View.VISIBLE);
            kbdInput.requestFocus();
            InputMethodManager imm = (InputMethodManager) getSystemService(Context.INPUT_METHOD_SERVICE);
            imm.restartInput(kbdInput);
            imm.showSoftInput(kbdInput, InputMethodManager.SHOW_IMPLICIT);
        });
    }

    @Override
    public void setKeyboardText(String value) {
        runOnUiThread(() -> {
            if (value.equals(kbdInput.getText().toString())) {
                return;
            }
            settingText = true;
            kbdInput.setText(value);
            kbdInput.setSelection(kbdInput.getText().length());
            settingText = false;
        });
    }

    @Override
    public void hideKeyboard() {
        runOnUiThread(this::closeBar);
    }

    // ---------- Mises à jour ----------

    // Appelé par le jeu quand le nouvel APK est téléchargé et vérifié.
    // Renvoie "" si l'installeur d'Android s'ouvre, sinon un message.
    @Override
    public String installAPK(String path) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O
                && !getPackageManager().canRequestPackageInstalls()) {
            // Première mise à jour : Android demande d'autoriser SeaDogs à
            // installer des applis. On ouvre le bon réglage directement.
            runOnUiThread(() -> {
                try {
                    startActivity(new Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                            Uri.parse("package:" + getPackageName())));
                } catch (Exception ignored) {
                }
            });
            return "Autorise SeaDogs à installer des applis, reviens ici puis appuie sur Réessayer.";
        }
        try {
            Uri uri = FileProvider.getUriForFile(this, getPackageName() + ".updates", new File(path));
            Intent intent = new Intent(Intent.ACTION_VIEW);
            intent.setDataAndType(uri, "application/vnd.android.package-archive");
            intent.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION | Intent.FLAG_ACTIVITY_NEW_TASK);
            startActivity(intent);
            return "";
        } catch (Exception e) {
            return "Impossible d'ouvrir l'installeur : " + e.getMessage();
        }
    }

    // ---------- Notifications (Firebase) ----------
    //
    // Les notifications sont envoyées par le serveur via Firebase : c'est
    // Android (les services Google) qui les affiche, même appli fermée. Quand
    // le joueur est dans le jeu, Firebase ne les affiche pas (le serveur
    // n'en envoie d'ailleurs pas aux joueurs en jeu).

    private static final int REQ_NOTIFICATIONS = 4201;
    private static final String PREFS = "seadogs";

    // Identifiants = familles du serveur (server/internal/push).
    private void createNotificationChannels() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) {
            return;
        }
        NotificationManager nm = getSystemService(NotificationManager.class);
        if (nm == null) {
            return;
        }
        String[][] channels = {
                {"builds", "Chantiers et recherches", "Bâtiment, recherche ou navire terminé"},
                {"fleets", "Flottes", "Une flotte rentre au port"},
                {"pvp", "Attaques", "Flotte ennemie en approche, île attaquée"},
                {"social", "Amis et guilde", "Demandes d'ami, invitations de guilde"},
                {"messages", "Messages", "Messages privés, cadeaux, annonces"},
                {"daily", "Rappel du jour", "Récompense du jour à récupérer"},
        };
        for (String[] c : channels) {
            int importance = c[0].equals("pvp") ? NotificationManager.IMPORTANCE_HIGH
                    : c[0].equals("daily") ? NotificationManager.IMPORTANCE_DEFAULT
                    : NotificationManager.IMPORTANCE_HIGH;
            NotificationChannel ch = new NotificationChannel(c[0], c[1], importance);
            ch.setDescription(c[2]);
            nm.createNotificationChannel(ch);
        }
    }

    // Appelé par le jeu avec la configuration Firebase donnée par le serveur.
    @Override
    public void initPush(String apiKey, String appID, String projectID, String senderID) {
        runOnUiThread(() -> {
            try {
                if (FirebaseApp.getApps(this).isEmpty()) {
                    FirebaseOptions options = new FirebaseOptions.Builder()
                            .setApiKey(apiKey)
                            .setApplicationId(appID)
                            .setProjectId(projectID)
                            .setGcmSenderId(senderID)
                            .build();
                    FirebaseApp.initializeApp(this, options);
                }
                FirebaseMessaging.getInstance().getToken().addOnCompleteListener(task -> {
                    if (task.isSuccessful() && task.getResult() != null) {
                        Mobile.pushToken(task.getResult());
                    }
                });
            } catch (Exception ignored) {
                // Pas de services Google sur ce téléphone : pas de notifications.
            }
        });
    }

    @Override
    public boolean notificationsAllowed() {
        return NotificationManagerCompat.from(this).areNotificationsEnabled();
    }

    // Android 13+ : la fenêtre « Autoriser SeaDogs à envoyer des
    // notifications ? ». Si le joueur a déjà refusé (Android ne la montre
    // plus), ou sur un Android plus ancien, on ouvre les réglages de l'appli.
    @Override
    public void requestNotificationPermission() {
        runOnUiThread(() -> {
            if (notificationsAllowed()) {
                return;
            }
            SharedPreferences prefs = getSharedPreferences(PREFS, MODE_PRIVATE);
            boolean askedBefore = prefs.getBoolean("notif_permission_asked", false);
            if (Build.VERSION.SDK_INT >= 33
                    && checkSelfPermission("android.permission.POST_NOTIFICATIONS") != PackageManager.PERMISSION_GRANTED
                    && (!askedBefore || shouldShowRequestPermissionRationale("android.permission.POST_NOTIFICATIONS"))) {
                prefs.edit().putBoolean("notif_permission_asked", true).apply();
                requestPermissions(new String[]{"android.permission.POST_NOTIFICATIONS"}, REQ_NOTIFICATIONS);
                return;
            }
            openNotificationSettings();
        });
    }

    // Bouton « Quitter le jeu » des Réglages : ferme l'appli et la retire des
    // applis récentes, puis arrête le processus pour que le prochain
    // lancement reparte de zéro (le jeu Go ne sait pas redémarrer à chaud).
    @Override
    public void quitApp() {
        runOnUiThread(() -> {
            finishAndRemoveTask();
            new Handler(Looper.getMainLooper()).postDelayed(() -> System.exit(0), 400);
        });
    }

    private void openNotificationSettings() {
        try {
            Intent intent = new Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS);
            intent.putExtra(Settings.EXTRA_APP_PACKAGE, getPackageName());
            startActivity(intent);
        } catch (Exception e) {
            try {
                startActivity(new Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                        Uri.parse("package:" + getPackageName())));
            } catch (Exception ignored) {
            }
        }
    }

    // ---------- Erreur grave ----------

    void showFatalError(Exception e) {
        runOnUiThread(() -> new AlertDialog.Builder(this)
                .setTitle("SeaDogs a rencontré un problème")
                .setMessage(String.valueOf(e.getMessage()) + "\n\nVersion " + Mobile.version())
                .setPositiveButton("Fermer", (d, w) -> finish())
                .setCancelable(false)
                .show());
    }
}
