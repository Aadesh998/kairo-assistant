package dev.kairo.kairo_app

import android.app.AlarmManager
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.os.Build
import org.json.JSONArray
import org.json.JSONObject

/**
 * Rings for health habits, tasks and meetings from a list Kairo sent earlier, so
 * they arrive on time even when the computer is off.
 */
object Reminders {
    private const val LIST = "reminders"
    private const val SHOWN = "reminders_shown"
    private const val LATE = 30 * 60_000L

    /** Takes a new list: whatever is no longer on it is done or gone. */
    @Synchronized
    fun save(context: Context, list: JSONArray) {
        val prefs = AlertService.prefs(context)
        val keys = items(list).map { it.getString("key") }.toSet()
        val shown = prefs.getStringSet(SHOWN, emptySet())!!
        val manager = context.getSystemService(NotificationManager::class.java)
        for (key in shown - keys) manager.cancel(key, 4)
        prefs.edit().putString(LIST, list.toString()).putStringSet(SHOWN, shown intersect keys).apply()
        ring(context)
    }

    /** Shows what is due now and sets the alarm for the next one. */
    @Synchronized
    fun ring(context: Context) {
        val prefs = AlertService.prefs(context)
        val now = System.currentTimeMillis()
        val all = items(JSONArray(prefs.getString(LIST, "[]")))
        val shown = prefs.getStringSet(SHOWN, emptySet())!!.toMutableSet()
        val manager = context.getSystemService(NotificationManager::class.java)
        AlertService.createChannels(context)
        for (r in all) {
            val at = r.getLong("at")
            if (at > now || at < now - LATE || !shown.add(r.getString("key"))) continue
            val channel = if (r.getString("kind") == "health") AlertService.HEALTH else AlertService.TIMED
            manager.notify(r.getString("key"), 4, AlertService.notification(context, channel, r.getString("title"), r.getString("text"), "today").setWhen(at).setShowWhen(true).build())
        }
        prefs.edit().putStringSet(SHOWN, shown).apply()
        val next = all.map { it.getLong("at") }.filter { it > now }.minOrNull() ?: return
        val alarms = context.getSystemService(AlarmManager::class.java)
        // Without the exact permission Android may ring a few minutes late.
        if (Build.VERSION.SDK_INT < 31 || alarms.canScheduleExactAlarms()) {
            alarms.setExactAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, next, alarm(context))
        } else {
            alarms.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, next, alarm(context))
        }
    }

    fun clear(context: Context) {
        context.getSystemService(AlarmManager::class.java).cancel(alarm(context))
        AlertService.prefs(context).edit().remove(LIST).remove(SHOWN).apply()
    }

    private fun items(list: JSONArray): List<JSONObject> = (0 until list.length()).map { list.getJSONObject(it) }

    private fun alarm(context: Context) =
        PendingIntent.getBroadcast(context, 0, Intent(context, ReminderReceiver::class.java), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
}

class ReminderReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) = Reminders.ring(context)
}
