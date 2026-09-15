package app.lumi

import android.app.Application
import android.app.NotificationChannel
import android.app.NotificationManager
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import app.lumi.data.Prefs
import app.lumi.net.Api
import app.lumi.work.NotifyWorker
import java.util.concurrent.TimeUnit

class App : Application() {
    lateinit var prefs: Prefs
        private set
    lateinit var api: Api
        private set

    override fun onCreate() {
        super.onCreate()
        instance = this
        prefs = Prefs(this)
        api = Api(prefs)
        val nm = getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(NotificationChannel(CHANNEL, "Lumi", NotificationManager.IMPORTANCE_DEFAULT).apply {
            description = "Заканчивается средство, подешевело, акции, челленджи"
        })
        // The notification centre is polled: no push service on Android yet,
        // and a check every fifteen minutes costs nothing a person notices.
        WorkManager.getInstance(this).enqueueUniquePeriodicWork(
            "notify", ExistingPeriodicWorkPolicy.KEEP,
            PeriodicWorkRequestBuilder<NotifyWorker>(15, TimeUnit.MINUTES).build(),
        )
    }

    companion object {
        const val CHANNEL = "lumi"
        lateinit var instance: App
            private set
    }
}
