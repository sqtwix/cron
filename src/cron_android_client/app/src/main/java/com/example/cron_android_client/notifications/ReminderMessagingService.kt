package com.example.cron_android_client.notifications

import android.Manifest
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.util.Log
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import com.example.cron_android_client.MainActivity
import com.example.cron_android_client.R
import com.example.cron_android_client.data.BusApi
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import java.text.SimpleDateFormat
import java.util.Locale
import java.util.TimeZone

class ReminderMessagingService : FirebaseMessagingService() {
    // The backend uses registration-token delivery.
    @Suppress("OVERRIDE_DEPRECATION")
    override fun onNewToken(token: String) {
        try {
            runBlocking { withTimeout(10_000) { BusApi.get(applicationContext).registerRefreshedFCM(token) } }
        } catch (_: Exception) {
            // The current token is registered again on the next app launch.
            Log.w("BusReminder", "Push destination update failed")
        }
    }

    override fun onMessageReceived(message: RemoteMessage) {
        val expiry = expiryMillis(message.data["expires_at"]) ?: return
        if (System.currentTimeMillis() >= expiry) return
        val title = message.data["title"] ?: return
        val body = message.data["body"] ?: return
        if (Build.VERSION.SDK_INT >= 33 &&
            ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) return

        val manager = getSystemService(NotificationManager::class.java)
        if (Build.VERSION.SDK_INT >= 26) {
            manager.createNotificationChannel(
                NotificationChannel(CHANNEL, "Bus reminders", NotificationManager.IMPORTANCE_HIGH)
            )
        }
        val intent = Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP)
        val action = PendingIntent.getActivity(this, 0, intent, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        val notification = NotificationCompat.Builder(this, CHANNEL)
            .setSmallIcon(R.drawable.ic_bus_notification)
            .setContentTitle(title)
            .setContentText(body)
            .setStyle(NotificationCompat.BigTextStyle().bigText(body))
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setCategory(NotificationCompat.CATEGORY_REMINDER)
            .setContentIntent(action)
            .setAutoCancel(true)
            .setTimeoutAfter((expiry - System.currentTimeMillis()).coerceAtLeast(1))
            .build()
        NotificationManagerCompat.from(this).notify(System.currentTimeMillis().toInt(), notification)
    }

    companion object {
        private const val CHANNEL = "bus_reminders"
    }
}

// The backend publishes RFC 3339 UTC values, with optional fractional seconds.
private fun expiryMillis(value: String?): Long? {
    if (value == null || !Regex("\\d{4}-\\d{2}-\\d{2}T\\d{2}:\\d{2}:\\d{2}(\\.\\d+)?Z").matches(value)) return null
    val wholeSeconds = value.substringBefore('.').removeSuffix("Z") + "Z"
    return runCatching {
        SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ss'Z'", Locale.ROOT).apply {
            timeZone = TimeZone.getTimeZone("UTC")
            isLenient = false
        }.parse(wholeSeconds)?.time
    }.getOrNull()
}
