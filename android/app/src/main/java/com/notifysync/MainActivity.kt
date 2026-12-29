package com.notifysync

import android.Manifest
import android.app.Activity
import android.content.ComponentName
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import android.provider.Settings
import android.widget.Button
import android.widget.EditText
import android.widget.TextView
import android.widget.Toast
import com.google.mlkit.vision.barcode.common.Barcode
import com.google.mlkit.vision.codescanner.GmsBarcodeScannerOptions
import com.google.mlkit.vision.codescanner.GmsBarcodeScanning

class MainActivity : Activity() {

    private lateinit var db: QueueDb
    private lateinit var statusText: TextView
    private lateinit var tokenInput: EditText

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_main)

        db = QueueDb(this)
        statusText = findViewById(R.id.statusText)
        tokenInput = findViewById(R.id.tokenInput)

        val prefs = getSharedPreferences("prefs", MODE_PRIVATE)
        tokenInput.setText(prefs.getString("token", ""))

        findViewById<Button>(R.id.scanBtn).setOnClickListener {
            val opts = GmsBarcodeScannerOptions.Builder()
                .setBarcodeFormats(Barcode.FORMAT_QR_CODE)
                .build()
            GmsBarcodeScanning.getClient(this, opts).startScan()
                .addOnSuccessListener { barcode ->
                    val raw = barcode.rawValue?.trim().orEmpty()
                    val token = raw.removePrefix("notifysync://")
                    if (token.isNotEmpty()) {
                        tokenInput.setText(token)
                        prefs.edit().putString("token", token).apply()
                        SyncService.kick(this)
                        Toast.makeText(this, "Paired via QR!", Toast.LENGTH_SHORT).show()
                        refreshStatus()
                    }
                }
                .addOnFailureListener {
                    Toast.makeText(this, "QR scan failed: ${it.message}", Toast.LENGTH_SHORT).show()
                }
        }

        findViewById<Button>(R.id.saveBtn).setOnClickListener {
            val token = tokenInput.text.toString().trim()
            prefs.edit().putString("token", token).apply()
            SyncService.kick(this)
            Toast.makeText(this, "Token saved", Toast.LENGTH_SHORT).show()
            refreshStatus()
        }

        findViewById<Button>(R.id.permBtn).setOnClickListener {
            startActivity(Intent(Settings.ACTION_NOTIFICATION_LISTENER_SETTINGS))
        }

        findViewById<Button>(R.id.syncBtn).setOnClickListener {
            SyncService.kick(this)
            refreshStatus()
        }

        val needed = mutableListOf<String>()
        if (Build.VERSION.SDK_INT >= 33 &&
            checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            needed.add(Manifest.permission.POST_NOTIFICATIONS)
        }
        if (checkSelfPermission(Manifest.permission.RECEIVE_SMS) != PackageManager.PERMISSION_GRANTED) {
            needed.add(Manifest.permission.RECEIVE_SMS)
        }
        if (needed.isNotEmpty()) {
            requestPermissions(needed.toTypedArray(), 100)
        }
    }

    override fun onResume() {
        super.onResume()
        refreshStatus()
    }

    private fun refreshStatus() {
        val enabled = isListenerEnabled()
        val smsOk = checkSelfPermission(Manifest.permission.RECEIVE_SMS) == PackageManager.PERMISSION_GRANTED
        val queued = db.count()
        statusText.text = "Notification access: ${if (enabled) "ON" else "OFF"}\n" +
            "SMS access: ${if (smsOk) "ON" else "OFF"}\n" +
            "Queued: $queued"
    }

    private fun isListenerEnabled(): Boolean {
        val flat = Settings.Secure.getString(contentResolver, "enabled_notification_listeners") ?: return false
        val me = ComponentName(this, NotifListener::class.java).flattenToString()
        return flat.split(":").any { it == me }
    }
}
