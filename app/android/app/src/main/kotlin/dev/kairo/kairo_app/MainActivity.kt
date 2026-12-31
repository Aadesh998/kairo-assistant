package dev.kairo.kairo_app

import android.Manifest
import android.annotation.SuppressLint
import android.app.NotificationManager
import android.content.ActivityNotFoundException
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.PowerManager
import android.provider.OpenableColumns
import android.provider.Settings
import android.speech.RecognizerIntent
import android.speech.tts.TextToSpeech
import android.speech.tts.UtteranceProgressListener
import android.util.Log
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel
import java.io.File
import java.io.IOException
import java.util.UUID
import kotlin.concurrent.thread

class MainActivity : FlutterActivity() {
    private var channel: MethodChannel? = null
    private var heard: MethodChannel.Result? = null
    private var voice: TextToSpeech? = null
    private var picked: MethodChannel.Result? = null
    private val copies by lazy { File(cacheDir, "attach") }

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        channel = MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "kairo/alerts").apply {
            setMethodCallHandler { call, result ->
                when (call.method) {
                    "start" -> {
                        start()
                        result.success(takeSession(intent))
                    }
                    "files" -> {
                        AlertService.running?.reconnect()
                        result.success(null)
                    }
                    "stop" -> {
                        AlertService.stop(this@MainActivity)
                        result.success(null)
                    }
                    else -> result.notImplemented()
                }
            }
        }
        thread { copies.listFiles()?.filter { it.lastModified() < System.currentTimeMillis() - 86_400_000 }?.forEach { it.deleteRecursively() } }
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "kairo/device").setMethodCallHandler { call, result ->
            when (call.method) {
                "listen" -> listen(result)
                "pick" -> pick(result)
                "speak" -> speak(call.arguments as String, result)
                "download" -> {
                    Downloads.start(this, call.argument("url")!!, call.argument("token")!!, call.argument("name")!!)
                    result.success(null)
                }
                else -> result.notImplemented()
            }
        }
    }

    /** Android's own speech recognition, in the phone's language. */
    private fun listen(result: MethodChannel.Result) {
        heard?.success("")
        heard = result
        val ask = Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH)
            .putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)
        try {
            startActivityForResult(ask, LISTEN)
        } catch (e: ActivityNotFoundException) {
            heard = null
            result.error("none", "no speech recognition", null)
        }
    }

    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode == PICK) return copy(data)
        if (requestCode != LISTEN) return
        heard?.success(data?.getStringArrayListExtra(RecognizerIntent.EXTRA_RESULTS)?.firstOrNull() ?: "")
        heard = null
    }

    private fun pick(result: MethodChannel.Result) {
        picked?.success(emptyList<String>())
        picked = result
        val ask = Intent(Intent.ACTION_OPEN_DOCUMENT)
            .addCategory(Intent.CATEGORY_OPENABLE)
            .setType("*/*")
            .putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true)
        startActivityForResult(ask, PICK)
    }

    /** Copies the picked files to paths the app can read, without holding them in memory. */
    private fun copy(data: Intent?) {
        val result = picked ?: return
        picked = null
        val clip = data?.clipData
        val uris = if (clip != null) (0 until clip.itemCount).map { clip.getItemAt(it).uri } else listOfNotNull(data?.data)
        thread {
            try {
                val paths = uris.map { uri ->
                    val name = contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { if (it.moveToFirst()) it.getString(0) else null }
                    val folder = File(copies, UUID.randomUUID().toString()).apply { mkdirs() }
                    val copy = File(folder, File(name ?: "file").name)
                    (contentResolver.openInputStream(uri) ?: throw IOException("no data")).use { from -> copy.outputStream().use { from.copyTo(it) } }
                    copy.path
                }
                runOnUiThread { result.success(paths) }
            } catch (e: Exception) { // each app that offers files fails in its own way
                Log.w("Kairo", "file not read", e)
                runOnUiThread { result.error("unreadable", e.message, null) }
            }
        }
    }

    /** Answers when the text is read to the end or stopped. */
    private fun speak(text: String, result: MethodChannel.Result) {
        voice?.shutdown()
        voice = null
        if (text.isBlank()) return result.success(null)
        var open = true
        val done = { runOnUiThread { if (open) { open = false; result.success(null) } } }
        lateinit var engine: TextToSpeech
        engine = TextToSpeech(this) { status ->
            if (status != TextToSpeech.SUCCESS) return@TextToSpeech done()
            // One call takes only so much text, so long replies go in parts.
            val parts = text.chunked(TextToSpeech.getMaxSpeechInputLength() - 1)
            engine.setOnUtteranceProgressListener(object : UtteranceProgressListener() {
                override fun onStart(id: String) {}
                override fun onDone(id: String) { if (id == "${parts.size - 1}") done() }
                override fun onStop(id: String, interrupted: Boolean) = done()
                @Deprecated("Deprecated in Java")
                override fun onError(id: String) = done()
            })
            parts.forEachIndexed { i, part -> engine.speak(part, TextToSpeech.QUEUE_ADD, null, "$i") }
        }
        voice = engine
    }

    override fun onDestroy() {
        voice?.shutdown()
        super.onDestroy()
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        takeSession(intent)?.let { channel?.invokeMethod("open", it) }
    }

    /** The chat a tapped notification belongs to, once. */
    private fun takeSession(intent: Intent): String? {
        if (intent.flags and Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY != 0) return null
        return intent.getStringExtra(AlertService.SESSION).also { intent.removeExtra(AlertService.SESSION) }
    }

    private fun start() {
        if (getSystemService(NotificationManager::class.java).areNotificationsEnabled()) {
            AlertService.start(this)
            keepAwake()
        } else if (Build.VERSION.SDK_INT >= 33) {
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), 1) // Android stops asking after two refusals
        }
    }

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<out String>, grantResults: IntArray) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        if (getSystemService(NotificationManager::class.java).areNotificationsEnabled()) start()
    }

    /** Asks once to be left running while the phone sleeps. */
    @SuppressLint("BatteryLife") // not a Play Store app, and useless when asleep
    private fun keepAwake() {
        val prefs = AlertService.prefs(this)
        if (getSystemService(PowerManager::class.java).isIgnoringBatteryOptimizations(packageName) || prefs.getBoolean("asked", false)) return
        prefs.edit().putBoolean("asked", true).apply()
        runCatching { startActivity(Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:$packageName"))) }
    }

    override fun onStart() {
        super.onStart()
        AlertService.appOpen = true
    }

    override fun onStop() {
        super.onStop()
        AlertService.appOpen = false
        AlertService.running?.showQuestions()
    }

    private companion object {
        const val LISTEN = 7
        const val PICK = 8
    }
}
