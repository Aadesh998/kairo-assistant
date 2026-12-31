package dev.kairo.kairo_app

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.net.ConnectivityManager
import android.net.Network
import android.os.IBinder
import android.util.Log
import org.json.JSONException
import org.json.JSONObject
import java.io.IOException
import java.net.HttpURLConnection
import java.net.Proxy
import java.net.URL
import java.util.concurrent.Semaphore
import java.util.concurrent.TimeUnit
import kotlin.concurrent.thread

/**
 * Stays connected to Kairo over Tailscale while the app is closed and turns its
 * alerts and open questions into notifications. No Google service is involved.
 */
class AlertService : Service() {
    companion object {
        const val SESSION = "session"
        private const val STATUS = "status"
        private const val ASKS = "asks"
        private const val UPDATES = "updates"
        const val TIMED = "timed"
        const val HEALTH = "health"

        @Volatile var appOpen = false
        @Volatile var running: AlertService? = null

        fun prefs(context: Context) = context.getSharedPreferences("alerts", Context.MODE_PRIVATE)!!

        /** Address and token, as the Flutter side saved them when pairing. */
        private fun account(context: Context): Pair<String, String>? {
            val saved = context.getSharedPreferences("FlutterSharedPreferences", Context.MODE_PRIVATE)
            return Pair(saved.getString("flutter.address", null) ?: return null, saved.getString("flutter.token", null) ?: return null)
        }

        /** The switch in the app's settings, on unless the owner turned it off. */
        private fun takesFiles(context: Context) =
            context.getSharedPreferences("FlutterSharedPreferences", Context.MODE_PRIVATE).getBoolean("flutter.receive_files", true)

        fun start(context: Context) {
            if (account(context) == null) return
            try {
                context.startForegroundService(Intent(context, AlertService::class.java))
            } catch (e: IllegalStateException) { // Android refuses this from the background
                Log.w("Kairo", "alerts not started", e)
            }
        }

        fun stop(context: Context) {
            context.stopService(Intent(context, AlertService::class.java))
            context.getSystemService(NotificationManager::class.java).cancelAll()
            prefs(context).edit().remove("last").remove("last_file").apply()
            Reminders.clear(context)
        }

        fun createChannels(context: Context) = context.getSystemService(NotificationManager::class.java).createNotificationChannels(
            listOf(
                NotificationChannel(ASKS, "Needs your OK", NotificationManager.IMPORTANCE_HIGH),
                NotificationChannel(TIMED, "Tasks and meetings", NotificationManager.IMPORTANCE_HIGH),
                NotificationChannel(HEALTH, "Health reminders", NotificationManager.IMPORTANCE_DEFAULT),
                NotificationChannel(UPDATES, "Replies and updates", NotificationManager.IMPORTANCE_DEFAULT),
                NotificationChannel(STATUS, "Connection", NotificationManager.IMPORTANCE_MIN),
            ),
        )

        fun notification(context: Context, channel: String, title: String, text: String, session: String): Notification.Builder {
            val open = Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            if (session.isNotEmpty()) open.putExtra(SESSION, session)
            return Notification.Builder(context, channel)
                .setSmallIcon(R.drawable.ic_alert)
                .setColor(0xFF6A53D6.toInt())
                .setContentTitle(title)
                .setContentText(text)
                .setStyle(Notification.BigTextStyle().bigText(text))
                .setAutoCancel(true)
                .setContentIntent(PendingIntent.getActivity(context, session.hashCode(), open, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT))
        }
    }

    private val manager by lazy { getSystemService(NotificationManager::class.java) }
    private val retry = Semaphore(0)
    @Volatile private var stopped = false
    @Volatile private var connection: HttpURLConnection? = null
    private var questions = mapOf<String, JSONObject>()
    private val shown = mutableSetOf<String>()

    private val network = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) = retry.release()
    }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        createChannels(this)
        startForeground(1, notification(this, STATUS, "Kairo", "Connected for alerts and files", "").setOngoing(true).build())
        running = this
        getSystemService(ConnectivityManager::class.java).registerDefaultNetworkCallback(network)
        thread(name = "kairo-alerts") { watch() }
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        retry.release() // the app was opened: reconnect now if waiting
        return START_STICKY
    }

    override fun onDestroy() {
        stopped = true
        running = null
        getSystemService(ConnectivityManager::class.java).unregisterNetworkCallback(network)
        retry.release()
        thread { connection?.disconnect() } // closes a socket, not allowed on the main thread
        super.onDestroy()
    }

    private fun watch() {
        var pause = 5L
        while (!stopped) {
            val (address, token) = account(this) ?: return stopSelf()
            try {
                val last = prefs(this).getLong("last", -1)
                val lastFile = prefs(this).getLong("last_file", -1)
                val url = URL(
                    "http://$address/api/alerts?rings" + (if (last < 0) "" else "&after=$last") +
                        if (!takesFiles(this)) "" else if (lastFile < 0) "&files" else "&files=$lastFile",
                )
                val http = url.openConnection(Proxy.NO_PROXY) as HttpURLConnection
                connection = http
                http.connectTimeout = 15_000
                http.readTimeout = 150_000 // Kairo writes every minute
                http.setRequestProperty("Authorization", "Bearer $token")
                if (http.responseCode == 401) return stopSelf() // no longer paired
                http.inputStream.bufferedReader().use { lines ->
                    while (!stopped) {
                        val state = JSONObject(lines.readLine() ?: break)
                        show(state)
                        fetch(state, address, token)
                        pause = 5
                    }
                }
            } catch (e: IOException) {
                Log.i("Kairo", "alerts: $e")
            } catch (e: JSONException) {
                Log.w("Kairo", "alerts: $e")
            } finally {
                connection?.disconnect()
            }
            retry.drainPermits()
            if (!stopped) retry.tryAcquire(pause, TimeUnit.SECONDS)
            pause = (pause * 2).coerceAtMost(300)
        }
    }

    /** Connects again, to tell Kairo about a changed setting. */
    fun reconnect() {
        thread {
            connection?.disconnect()
            Thread.sleep(500) // until the old connection has ended
            retry.release()
        }
    }

    private fun fetch(state: JSONObject, address: String, token: String) {
        val files = state.optJSONArray("files") ?: return
        for (i in 0 until files.length()) {
            val f = files.getJSONObject(i)
            try {
                Downloads.start(this, "http://$address/api/files/${f.getLong("id")}", token, f.getString("name"))
            } catch (e: RuntimeException) { // the downloader is turned off, or the name is not allowed
                Log.w("Kairo", "file not fetched", e)
                manager.notify("file ${f.getLong("id")}", 2, notification(this, UPDATES, "Could not receive ${f.getString("name")}", "Open its chat in Kairo to try again.", "").build())
            }
        }
        prefs(this).edit().putLong("last_file", state.getLong("last_file")).apply()
    }

    private fun show(state: JSONObject) {
        val alerts = state.getJSONArray("alerts")
        for (i in 0 until alerts.length()) {
            val a = alerts.getJSONObject(i)
            val session = a.getString("session")
            if (appOpen && session.isNotEmpty() && session != "today") continue // the reply is on screen
            val title = a.getString("title")
            val text = a.getString("text")
            val lines = if (title.isEmpty() && '\n' in text) text.split("\n", limit = 2) else listOf(title.ifEmpty { "Kairo" }, text)
            manager.notify("alert ${a.getLong("id")}", 2, notification(this, UPDATES, lines[0], lines[1], session).build())
        }
        state.optJSONArray("reminders")?.let { Reminders.save(this, it) }
        val asks = state.getJSONArray("approvals")
        synchronized(this) {
            // The question is part of the key: ids start over when Kairo restarts.
            questions = (0 until asks.length()).map { asks.getJSONObject(it) }.associateBy { "ask ${it.getString("id")} ${it.getString("question")}" }
        }
        showQuestions()
        prefs(this).edit().putLong("last", state.getLong("last")).apply()
    }

    /** Matches the notifications to the open questions. An open app shows them itself. */
    @Synchronized
    fun showQuestions() {
        for (key in shown - questions.keys) manager.cancel(key, 3)
        shown.retainAll(questions.keys)
        if (appOpen || stopped) return
        for ((key, q) in questions) {
            if (!shown.add(key)) continue
            val lines = q.getString("question").split("\n", limit = 2)
            manager.notify(key, 3, notification(this, ASKS, lines[0], lines.getOrElse(1) { "Tap to answer" }, q.getString("session")).build())
        }
    }
}

/** Starts listening again after a restart of the phone or an app update. */
class StartReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action == Intent.ACTION_BOOT_COMPLETED || intent.action == Intent.ACTION_MY_PACKAGE_REPLACED) {
            AlertService.start(context)
            Reminders.ring(context) // Android forgets alarms when it restarts
        }
    }
}
