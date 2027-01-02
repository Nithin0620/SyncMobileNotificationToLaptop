package com.notifysync

import android.app.Notification
import android.service.notification.NotificationListenerService
import android.service.notification.StatusBarNotification
import android.util.Log
import java.util.UUID

class NotifListener : NotificationListenerService() {

    private lateinit var db: QueueDb
    private val lastHashByKey = HashMap<String, Int>()

    override fun onCreate() {
        super.onCreate()
        db = QueueDb(this)
    }

    override fun onNotificationPosted(sbn: StatusBarNotification) {
        if (sbn.packageName == packageName) return

        val prefs = getSharedPreferences("prefs", MODE_PRIVATE)
        val blocked = prefs.getStringSet("blocked_apps", emptySet()) ?: emptySet()
        if (blocked.contains(sbn.packageName)) return

        val n = sbn.notification
        if ((n.flags and Notification.FLAG_ONGOING_EVENT) != 0) return
        if ((n.flags and Notification.FLAG_GROUP_SUMMARY) != 0) return

        val extras = n.extras
        val title = extras.getCharSequence(Notification.EXTRA_TITLE)?.toString()?.trim().orEmpty()
        var body = (extras.getCharSequence(Notification.EXTRA_BIG_TEXT)
            ?: extras.getCharSequence(Notification.EXTRA_TEXT))?.toString()?.trim().orEmpty()
        if (body.isEmpty()) {
            val lines = extras.getCharSequenceArray(Notification.EXTRA_TEXT_LINES)
            if (!lines.isNullOrEmpty()) {
                body = lines.joinToString("\n") { it.toString().trim() }.trim()
            }
        }
        Log.d("NotifySync", "notif pkg=${sbn.packageName} title='$title' bodyLen=${body.length}")
        if (title.isEmpty() && body.isEmpty()) return

        val contentHash = (title + "\n" + body).hashCode()
        if (lastHashByKey[sbn.key] == contentHash) return
        lastHashByKey[sbn.key] = contentHash

        val appName = runCatching {
            val ai = packageManager.getApplicationInfo(sbn.packageName, 0)
            packageManager.getApplicationLabel(ai).toString()
        }.getOrDefault(sbn.packageName)

        getSharedPreferences("seen_apps", MODE_PRIVATE)
            .edit()
            .putString(sbn.packageName, appName)
            .apply()

        db.enqueue(
            QueuedNotif(
                id = UUID.randomUUID().toString(),
                app = appName,
                title = title,
                body = body,
                ts = System.currentTimeMillis(),
            )
        )

        SyncService.kick(this)
    }
}
