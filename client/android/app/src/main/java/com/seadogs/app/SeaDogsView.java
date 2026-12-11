package com.seadogs.app;

import android.content.Context;
import android.util.AttributeSet;
import android.util.Log;

import com.seadogs.mobile.EbitenView;

// La vue qui affiche le jeu (fournie par Ebiten). On ne change que ce qui
// se passe si le jeu plante : un message au lieu d'une fermeture brutale.
public class SeaDogsView extends EbitenView {
    public SeaDogsView(Context context) {
        super(context);
    }

    public SeaDogsView(Context context, AttributeSet attrs) {
        super(context, attrs);
    }

    @Override
    protected void onErrorOnGameUpdate(Exception e) {
        Log.e("SeaDogs", "Erreur du jeu", e);
        if (getContext() instanceof MainActivity) {
            ((MainActivity) getContext()).showFatalError(e);
        }
    }
}
