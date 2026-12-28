package com.notifysync

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.provider.Telephony
import android.util.Log
import java.util.UUID

class SmsReceiver : BroadcastReceiver() {

    override fun onReceive(context: Context, intent: Intent?) {
        if (intent?.action != Telephony.Sms.Intents.SMS_RECEIVED_ACTION) return

        val msgs = Telephony.Sms.Intents.getMessagesFromIntent(intent)
        if (msgs.isNullOrEmpty()) return

        val sender = msgs[0].displayOriginatingAddress ?: "SMS"
        val body = msgs.joinToString("") { it.displayMessageBody.orEmpty() }.trim()
        Log.d("NotifySync", "sms from=$sender len=${body.length}")
        if (body.isEmpty()) return

        QueueDb(context).enqueue(
            QueuedNotif(
                id = UUID.randomUUID().toString(),
                app = "SMS",
                title = sender,
                body = body,
                ts = System.currentTimeMillis(),
            )
        )
        SyncService.kick(context)
    }
}
