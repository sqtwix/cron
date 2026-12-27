package com.example.cron_android_client

import android.Manifest
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.lifecycle.lifecycleScope
import com.example.cron_android_client.data.BusApi
import com.example.cron_android_client.ui.BusReminderApp
import com.example.cron_android_client.ui.theme.Cron_android_clientTheme
import com.google.firebase.FirebaseApp
import com.google.firebase.messaging.FirebaseMessaging
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

class MainActivity : ComponentActivity() {
    private val notificationError = mutableStateOf<String?>(null)
    private val localNetworkReady = mutableStateOf(true)
    private val permission = registerForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        notificationError.value = if (granted) null else "Notification permission is required for reminders."
    }
    private val localPermission = registerForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        localNetworkReady.value = granted
        if (granted && FirebaseApp.getApps(this).isNotEmpty()) requestNotificationPermission()
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        val api = BusApi.get(applicationContext)
        val firebaseReady = FirebaseApp.getApps(this).isNotEmpty()
        val requiresLocalPermission = BuildConfig.DEBUG && Build.VERSION.SDK_INT >= 37 &&
            BuildConfig.BACKEND_URL.startsWith("http://")
        localNetworkReady.value = !requiresLocalPermission ||
            ContextCompat.checkSelfPermission(this, LOCAL_NETWORK) == PackageManager.PERMISSION_GRANTED
        if (!localNetworkReady.value) localPermission.launch(LOCAL_NETWORK)
        else if (firebaseReady) requestNotificationPermission()
        setContent {
            Cron_android_clientTheme {
                if (localNetworkReady.value) {
                    BusReminderApp(
                        api = api,
                        notificationError = notificationError.value,
                        onAccountReady = {
                            if (firebaseReady) registerPush(api)
                        }
                    )
                } else {
                    Surface(Modifier.fillMaxSize()) {
                        Column(
                            Modifier.fillMaxSize().padding(24.dp),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(16.dp, Alignment.CenterVertically)
                        ) {
                            Text("Allow local network access to connect to the development backend.")
                            Button(onClick = { localPermission.launch(LOCAL_NETWORK) }) {
                                Text("Connect to local backend")
                            }
                        }
                    }
                }
            }
        }
    }

    private fun requestNotificationPermission() {
        if (Build.VERSION.SDK_INT >= 33 &&
            ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            permission.launch(Manifest.permission.POST_NOTIFICATIONS)
        }
    }

    // The existing backend targets FCM registration tokens in HTTP v1 requests.
    @Suppress("DEPRECATION")
    private fun registerPush(api: BusApi) {
        FirebaseMessaging.getInstance().token.addOnCompleteListener(this) { task ->
            if (!task.isSuccessful) {
                notificationError.value = "Unable to register notifications. Refresh to retry."
                return@addOnCompleteListener
            }
            lifecycleScope.launch {
                try {
                    api.registerFCM(task.result)
                    if (Build.VERSION.SDK_INT < 33 ||
                        ContextCompat.checkSelfPermission(this@MainActivity, Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED
                    ) notificationError.value = null
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                    notificationError.value = "Unable to register notifications. Refresh to retry."
                }
            }
        }
    }

    companion object {
        private const val LOCAL_NETWORK = "android.permission.ACCESS_LOCAL_NETWORK"
    }
}
