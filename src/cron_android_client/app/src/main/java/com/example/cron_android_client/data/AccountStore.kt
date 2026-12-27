package com.example.cron_android_client.data

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import java.security.KeyStore
import java.security.MessageDigest
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/** The bearer credential is the only persistent application data. */
internal class AccountStore(context: Context, backendUrl: String) {
    private val preferences = context.getSharedPreferences("account", Context.MODE_PRIVATE)
    private val entry = Base64.encodeToString(
        MessageDigest.getInstance("SHA-256").digest(backendUrl.toByteArray()),
        Base64.NO_WRAP
    )
    private val alias = "bus_reminder_account"

    fun read(): String? {
        val stored = preferences.getString(entry, null) ?: return null
        val encrypted = Base64.decode(stored, Base64.NO_WRAP)
        val key = keyStore().getKey(alias, null) as? SecretKey
            ?: error("The saved account credential is unavailable.")
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(128, encrypted.copyOfRange(0, 12)))
        return cipher.doFinal(encrypted.copyOfRange(12, encrypted.size)).toString(Charsets.UTF_8)
    }

    fun save(token: String) {
        val key = (keyStore().getKey(alias, null) as? SecretKey) ?: createKey()
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, key)
        val encrypted = cipher.iv + cipher.doFinal(token.toByteArray(Charsets.UTF_8))
        check(preferences.edit().putString(entry, Base64.encodeToString(encrypted, Base64.NO_WRAP)).commit()) {
            "Could not save the account credential."
        }
    }

    private fun keyStore() = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }

    private fun createKey(): SecretKey =
        KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").apply {
            init(
                KeyGenParameterSpec.Builder(
                    alias,
                    KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT
                ).setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                    .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                    .build()
            )
        }.generateKey()
}
