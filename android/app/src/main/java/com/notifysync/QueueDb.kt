package com.notifysync

import android.content.ContentValues
import android.content.Context
import android.database.sqlite.SQLiteDatabase
import android.database.sqlite.SQLiteOpenHelper

data class QueuedNotif(
    val id: String,
    val app: String,
    val title: String,
    val body: String,
    val ts: Long,
)

class QueueDb(context: Context) : SQLiteOpenHelper(context, "queue.db", null, 1) {

    override fun onCreate(db: SQLiteDatabase) {
        db.execSQL(
            """
            CREATE TABLE notifications (
                id TEXT PRIMARY KEY,
                app TEXT NOT NULL,
                title TEXT NOT NULL,
                body TEXT NOT NULL,
                ts INTEGER NOT NULL
            )
            """.trimIndent()
        )
    }

    override fun onUpgrade(db: SQLiteDatabase, oldVersion: Int, newVersion: Int) = Unit

    fun enqueue(item: QueuedNotif) {
        val cv = ContentValues().apply {
            put("id", item.id)
            put("app", item.app)
            put("title", item.title)
            put("body", item.body)
            put("ts", item.ts)
        }
        writableDatabase.insertWithOnConflict("notifications", null, cv, SQLiteDatabase.CONFLICT_IGNORE)
    }

    fun peekAll(limit: Int = 50): List<QueuedNotif> {
        val out = mutableListOf<QueuedNotif>()
        readableDatabase.rawQuery(
            "SELECT id, app, title, body, ts FROM notifications ORDER BY ts ASC LIMIT ?",
            arrayOf(limit.toString())
        ).use { c ->
            while (c.moveToNext()) {
                out.add(
                    QueuedNotif(
                        id = c.getString(0),
                        app = c.getString(1),
                        title = c.getString(2),
                        body = c.getString(3),
                        ts = c.getLong(4),
                    )
                )
            }
        }
        return out
    }

    fun delete(id: String) {
        writableDatabase.delete("notifications", "id = ?", arrayOf(id))
    }

    fun deleteBatch(ids: List<String>) {
        if (ids.isEmpty()) return
        val db = writableDatabase
        db.beginTransaction()
        try {
            for (id in ids) {
                db.delete("notifications", "id = ?", arrayOf(id))
            }
            db.setTransactionSuccessful()
        } finally {
            db.endTransaction()
        }
    }

    fun count(): Int {
        readableDatabase.rawQuery("SELECT COUNT(*) FROM notifications", null).use { c ->
            return if (c.moveToFirst()) c.getInt(0) else 0
        }
    }
}
