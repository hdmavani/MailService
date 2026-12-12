package com.mailservice.app.data

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

data class SavedSession(val server: String, val username: String, val token: String)

/**
 * Keeps the signed-in session between launches. The token is encrypted with
 * an AES-256-GCM key that lives in the Android Keystore and can't be exported;
 * the server address and username are stored plainly. The password is never
 * stored. App backup is off (see the manifest), so none of it leaves the device.
 */
class TokenStore(context: Context) {
    private val prefs = context.getSharedPreferences("session", Context.MODE_PRIVATE)

    fun load(): SavedSession? {
        val server = prefs.getString(KEY_SERVER, null) ?: return null
        val username = prefs.getString(KEY_USERNAME, null) ?: return null
        val sealed = prefs.getString(KEY_TOKEN, null) ?: return null
        val token = try {
            open(sealed)
        } catch (e: Exception) {
            // The key is gone (device reset, app data restored elsewhere): sign in again
            clear()
            return null
        }
        return SavedSession(server, username, token)
    }

    fun save(session: SavedSession) {
        prefs.edit()
            .putString(KEY_SERVER, session.server)
            .putString(KEY_USERNAME, session.username)
            .putString(KEY_TOKEN, seal(session.token))
            .apply()
    }

    // Forgets the token; the server and username stay to prefill sign-in
    fun clear() {
        prefs.edit().remove(KEY_TOKEN).apply()
    }

    fun lastServer(): String? = prefs.getString(KEY_SERVER, null)
    fun lastUsername(): String? = prefs.getString(KEY_USERNAME, null)

    private fun key(): SecretKey {
        val ks = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }
        (ks.getEntry(KEY_ALIAS, null) as? KeyStore.SecretKeyEntry)?.let { return it.secretKey }
        val gen = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, ANDROID_KEYSTORE)
        gen.init(
            KeyGenParameterSpec.Builder(KEY_ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256)
                .build()
        )
        return gen.generateKey()
    }

    private fun seal(plain: String): String {
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.ENCRYPT_MODE, key())
        val iv = cipher.iv
        val sealed = cipher.doFinal(plain.toByteArray())
        return Base64.encodeToString(iv + sealed, Base64.NO_WRAP)
    }

    private fun open(value: String): String {
        val bytes = Base64.decode(value, Base64.NO_WRAP)
        require(bytes.size > IV_BYTES)
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, bytes, 0, IV_BYTES))
        return String(cipher.doFinal(bytes, IV_BYTES, bytes.size - IV_BYTES))
    }

    private companion object {
        const val ANDROID_KEYSTORE = "AndroidKeyStore"
        const val KEY_ALIAS = "mailservice.session"
        const val TRANSFORMATION = "AES/GCM/NoPadding"
        const val IV_BYTES = 12
        const val KEY_SERVER = "server"
        const val KEY_USERNAME = "username"
        const val KEY_TOKEN = "token"
    }
}
