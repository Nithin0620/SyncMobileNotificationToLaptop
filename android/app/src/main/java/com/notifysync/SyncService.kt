package com.notifysync

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.Service
import android.content.Context
import android.content.Intent
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import java.util.concurrent.Executors

class SyncService : Service() {

    private val executor = Executors.newSingleThreadExecutor()
    private val handler = Handler(Looper.getMainLooper())
    private lateinit var db: QueueDb
    private lateinit var cm: ConnectivityManager

    private val retryTick = object : Runnable {
        override fun run() {
            triggerFlush()
            handler.postDelayed(this, 30_000L)
        }
    }

    private val wifiCallback = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) {
            triggerFlush()
        }
    }

    override fun onCreate() {
        super.onCreate()
        db = QueueDb(this)
        cm = getSystemService(ConnectivityManager::class.java)

        startForeground(1, buildServiceNotification())

        val req = NetworkRequest.Builder()
            .addTransportType(NetworkCapabilities.TRANSPORT_WIFI)
            .build()
        cm.registerNetworkCallback(req, wifiCallback)
        handler.postDelayed(retryTick, 30_000L)
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        triggerFlush()
        return START_STICKY
    }

    override fun onDestroy() {
        handler.removeCallbacks(retryTick)
        runCatching { cm.unregisterNetworkCallback(wifiCallback) }
        executor.shutdownNow()
        super.onDestroy()
    }

    override fun onBind(intent: Intent?): IBinder? = null

    private fun triggerFlush() {
        if (!isOnWifi()) return
        val token = getSharedPreferences("prefs", MODE_PRIVATE).getString("token", "") ?: ""
        executor.execute {
            SyncClient.flushQueue(db, token)
        }
    }

    private fun isOnWifi(): Boolean {
        val net = cm.activeNetwork ?: return false
        val caps = cm.getNetworkCapabilities(net) ?: return false
        return caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)
    }

    private fun buildServiceNotification(): Notification {
        val chId = "notifysync_fg"
        val nm = getSystemService(NotificationManager::class.java)
        if (nm.getNotificationChannel(chId) == null) {
            nm.createNotificationChannel(
                NotificationChannel(chId, "NotifySync", NotificationManager.IMPORTANCE_MIN)
            )
        }
        return Notification.Builder(this, chId)
            .setContentTitle("NotifySync active")
            .setContentText("Forwarding notifications on Wi-Fi")
            .setSmallIcon(android.R.drawable.stat_notify_sync)
            .setOngoing(true)
            .build()
    }

    companion object {
        fun kick(context: Context) {
            val intent = Intent(context, SyncService::class.java)
            context.startForegroundService(intent)
        }
    }
}
