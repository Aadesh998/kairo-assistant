package dev.kairo.kairo_app

import android.Manifest
import android.annotation.SuppressLint
import android.app.NotificationManager
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.PowerManager
import android.provider.Settings
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel

class MainActivity : FlutterActivity() {
    private var channel: MethodChannel? = null

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        channel = MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "kairo/alerts").apply {
            setMethodCallHandler { call, result ->
                when (call.method) {
                    "start" -> {
                        start()
                        result.success(takeSession(intent))
                    }
                    "stop" -> {
                        AlertService.stop(this@MainActivity)
                        result.success(null)
                    }
                    else -> result.notImplemented()
                }
            }
        }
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
}
