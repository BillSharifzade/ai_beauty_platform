package tj.hayat.beauty.work

import android.Manifest
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import androidx.work.CoroutineWorker
import androidx.work.WorkerParameters
import tj.hayat.beauty.App
import tj.hayat.beauty.MainActivity
import tj.hayat.beauty.R

/**
 * Reads the notification centre and shows what is new. Each server row is
 * shown once (its id is the notification id); marking it read is the
 * person's tap, not ours.
 */
class NotifyWorker(context: Context, params: WorkerParameters) : CoroutineWorker(context, params) {
    override suspend fun doWork(): Result {
        val app = App.instance
        if (app.prefs.tokenNow() == null) return Result.success()
        if (ContextCompat.checkSelfPermission(applicationContext, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) return Result.success()
        val items = runCatching { app.api.notifications() }.getOrElse { return Result.retry() }
        val shown = applicationContext.getSharedPreferences("shown", Context.MODE_PRIVATE)
        val nm = NotificationManagerCompat.from(applicationContext)
        for (n in items.filter { it.readAt == null }.take(5)) {
            val key = "n${n.id}"
            if (shown.getBoolean(key, false)) continue
            val intent = Intent(applicationContext, MainActivity::class.java).apply { putExtra("open", n.kind) }
            val pi = PendingIntent.getActivity(applicationContext, n.id.toInt(), intent, PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)
            val note = NotificationCompat.Builder(applicationContext, App.CHANNEL)
                .setSmallIcon(R.drawable.ic_launcher_foreground)
                .setContentTitle(n.title)
                .setContentText(n.body)
                .setStyle(NotificationCompat.BigTextStyle().bigText(n.body))
                .setContentIntent(pi)
                .setAutoCancel(true)
                .build()
            nm.notify(n.id.toInt(), note)
            shown.edit().putBoolean(key, true).apply()
        }
        return Result.success()
    }
}
