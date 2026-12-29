package com.notifysync

import android.util.Log
import org.json.JSONObject
import java.io.BufferedReader
import java.io.InputStreamReader
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.NetworkInterface
import java.net.Socket
import java.util.UUID

object SyncClient {
    private const val DISCOVER_PORT = 9877
    private const val BURST_KEEP_LATEST = 5

    fun discoverLaptop(): Pair<String, Int>? {
        DatagramSocket().use { sock ->
            sock.broadcast = true
            sock.soTimeout = 1500

            val req = "NOTIFYSYNC?".toByteArray()
            val targets = mutableSetOf(InetAddress.getByName("255.255.255.255"))
            runCatching {
                for (ni in NetworkInterface.getNetworkInterfaces()) {
                    if (!ni.isUp || ni.isLoopback) continue
                    for (ia in ni.interfaceAddresses) {
                        ia.broadcast?.let { targets.add(it) }
                    }
                }
            }
            for (addr in targets) {
                runCatching {
                    sock.send(DatagramPacket(req, req.size, addr, DISCOVER_PORT))
                }
            }

            val buf = ByteArray(128)
            val resp = DatagramPacket(buf, buf.size)
            return try {
                sock.receive(resp)
                val msg = String(resp.data, 0, resp.length).trim()
                val parts = msg.split(" ")
                if (parts.size == 2 && parts[0] == "NOTIFYSYNC") {
                    resp.address.hostAddress!! to parts[1].toInt()
                } else {
                    null
                }
            } catch (_: Exception) {
                null
            }
        }
    }

    fun flushQueue(db: QueueDb, token: String): Boolean {
        if (token.isBlank() || db.count() == 0) return true

        val (host, port) = discoverLaptop() ?: run {
            Log.d("NotifySync", "discoverLaptop failed")
            return false
        }
        Log.d("NotifySync", "flushing ${db.count()} to $host:$port")

        return try {
            Socket().use { sock ->
                sock.connect(InetSocketAddress(host, port), 3000)
                sock.soTimeout = 5000

                val out = sock.getOutputStream()
                val reader = BufferedReader(InputStreamReader(sock.getInputStream()))

                val authLine = JSONObject().put("token", token).toString() + "\n"
                out.write(authLine.toByteArray())
                out.flush()

                val total = db.count()
                if (total > BURST_KEEP_LATEST) {
                    val older = db.peekAll(total - BURST_KEEP_LATEST)
                    if (older.isNotEmpty() && !sendSummaryAndDelete(db, older, out, reader)) {
                        return false
                    }
                }

                while (true) {
                    val batch = db.peekAll(50)
                    if (batch.isEmpty()) break

                    for (item in batch) {
                        if (!sendAndAck(item, out, reader)) return false
                        db.delete(item.id)
                        if (batch.size > 1) Thread.sleep(250)
                    }
                }
                true
            }
        } catch (_: Exception) {
            false
        }
    }

    private fun sendSummaryAndDelete(
        db: QueueDb,
        older: List<QueuedNotif>,
        out: java.io.OutputStream,
        reader: BufferedReader,
    ): Boolean {
        val byApp = older.groupingBy { it.app }.eachCount()
            .entries.sortedByDescending { it.value }
            .take(4)
            .joinToString(", ") { "${it.key} (${it.value})" }

        val summary = QueuedNotif(
            id = UUID.randomUUID().toString(),
            app = "NotifySync",
            title = "${older.size} missed notifications",
            body = byApp,
            ts = System.currentTimeMillis(),
        )
        if (!sendAndAck(summary, out, reader)) return false
        db.deleteBatch(older.map { it.id })
        return true
    }

    private fun sendAndAck(
        item: QueuedNotif,
        out: java.io.OutputStream,
        reader: BufferedReader,
    ): Boolean {
        val line = JSONObject()
            .put("id", item.id)
            .put("app", item.app)
            .put("title", item.title)
            .put("body", item.body)
            .put("ts", item.ts)
            .toString() + "\n"

        out.write(line.toByteArray())
        out.flush()

        val ackLine = reader.readLine() ?: return false
        return JSONObject(ackLine).optString("ack") == item.id
    }
}
