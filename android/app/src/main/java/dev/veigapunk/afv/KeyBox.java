package dev.veigapunk.afv;

import android.content.Context;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyPermanentlyInvalidatedException;
import android.security.keystore.KeyProperties;
import android.util.AtomicFile;

import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.security.GeneralSecurityException;
import java.security.KeyStore;
import java.util.Arrays;

import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;

/**
 * The key of the afv store, sealed by a key in the phone's secure hardware that works once per
 * fingerprint, face or screen lock. Neither the app nor a copy of its files can open it alone.
 */
final class KeyBox {
    private static final String ALIAS = "afv", MODE = "AES/GCM/NoPadding";
    private static final int IV = 12;

    private final File store;
    private final AtomicFile sealed;

    KeyBox(Context context) {
        File dir = new File(context.getFilesDir(), "afv");
        dir.mkdirs();
        store = new File(dir, "store");
        sealed = new AtomicFile(new File(dir, "key.sealed"));
    }

    boolean exists() { return store.exists() && sealed.getBaseFile().exists(); }

    /** A cipher that {@link #seal} can use after the person has authenticated. Replaces any old key. */
    Cipher sealer() throws GeneralSecurityException {
        store.delete(); // a store without its key would only stand in the way of the login
        KeyGenerator generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore");
        generator.init(new KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
                .setKeySize(256)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setUserAuthenticationRequired(true)
                .setUserAuthenticationParameters(0, KeyProperties.AUTH_BIOMETRIC_STRONG | KeyProperties.AUTH_DEVICE_CREDENTIAL)
                .build());
        Cipher cipher = Cipher.getInstance(MODE);
        cipher.init(Cipher.ENCRYPT_MODE, generator.generateKey());
        return cipher;
    }

    void seal(Cipher cipher, byte[] key) throws GeneralSecurityException, IOException {
        byte[] body = cipher.doFinal(key), iv = cipher.getIV();
        FileOutputStream out = sealed.startWrite();
        try {
            out.write(iv);
            out.write(body);
            sealed.finishWrite(out);
        } catch (IOException e) {
            sealed.failWrite(out);
            throw e;
        }
    }

    /** Throws KeyPermanentlyInvalidatedException once the screen lock was removed. */
    Cipher opener() throws GeneralSecurityException, IOException {
        KeyStore keys = KeyStore.getInstance("AndroidKeyStore");
        keys.load(null);
        Cipher cipher = Cipher.getInstance(MODE);
        SecretKey key = (SecretKey) keys.getKey(ALIAS, null);
        if (key == null) throw new KeyPermanentlyInvalidatedException(); // Android deleted it with the screen lock
        cipher.init(Cipher.DECRYPT_MODE, key, new GCMParameterSpec(128, sealed.readFully(), 0, IV));
        return cipher;
    }

    byte[] open(Cipher cipher) throws GeneralSecurityException, IOException {
        byte[] all = sealed.readFully();
        return cipher.doFinal(Arrays.copyOfRange(all, IV, all.length));
    }

    /** Makes the store unreadable first, then deletes it. */
    void forget() {
        sealed.delete();
        try {
            KeyStore keys = KeyStore.getInstance("AndroidKeyStore");
            keys.load(null);
            keys.deleteEntry(ALIAS);
        } catch (GeneralSecurityException | IOException ignored) {
            // without the sealed file the entry opens nothing
        }
        store.delete();
    }
}
