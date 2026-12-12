package com.mailservice.app.notify

import android.Manifest
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.NetworkType
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import com.mailservice.app.MainActivity
import com.mailservice.app.R
import com.mailservice.app.data.ApiClient
import com.mailservice.app.data.ApiException
import com.mailservice.app.data.Email
import com.mailservice.app.data.TokenStore
import com.mailservice.app.util.Addresses
import java.io.IOException
import java.time.OffsetDateTime
import java.util.concurrent.TimeUnit

// New-mail notifications. There is no push service: Android wakes the app
// about every 15 minutes (WorkManager's shortest period, stretched when the
// phone saves battery) and it asks maild for unread inbox mail newer than
// the newest it has already announced.
object NewMail {
    private const val WORK = "new-mail"
    private const val CHANNEL = "new_mail"
    private const val PREFS = "notifications"
    private const val KEY_ON = "on"
    private const val KEY_NEWEST = "newest" // epoch millis of the newest known arrival; -1 unknown

    // Set by MainActivity: while the app is on screen the list shows new
    // mail itself, so nothing is announced
    @Volatile var foreground = false

    private fun prefs(context: Context) = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    fun enabled(context: Context) = prefs(context).getBoolean(KEY_ON, false)

    // Whether Android lets the app post notifications at all
    fun permitted(context: Context): Boolean =
        (Build.VERSION.SDK_INT < 33 ||
            ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED) &&
            NotificationManagerCompat.from(context).areNotificationsEnabled()

    // Turns checks on or off. Turning on starts from what is there now, so
    // mail that already arrived isn't announced.
    fun setEnabled(context: Context, on: Boolean) {
        prefs(context).edit().putBoolean(KEY_ON, on).putLong(KEY_NEWEST, -1).apply()
        if (on) schedule(context) else cancel(context)
    }

    // Called when a session starts (sign-in, or the app opening signed in)
    fun schedule(context: Context) {
        if (!enabled(context)) return
        val request = PeriodicWorkRequestBuilder<Worker>(15, TimeUnit.MINUTES)
            .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
            .build()
        WorkManager.getInstance(context).enqueueUniquePeriodicWork(WORK, ExistingPeriodicWorkPolicy.KEEP, request)
    }

    // Called on sign-out: nothing to check without a session
    fun cancel(context: Context) {
        WorkManager.getInstance(context).cancelUniqueWork(WORK)
        prefs(context).edit().putLong(KEY_NEWEST, -1).apply()
    }

    class Worker(context: Context, params: WorkerParameters) : CoroutineWorker(context, params) {
        override suspend fun doWork(): Result {
            val context = applicationContext
            if (!enabled(context)) return Result.success()
            val session = TokenStore(context).load() ?: return Result.success()
            val unread = try {
                ApiClient(session.server, session.token)
                    .listEmails(mapOf("folder" to "inbox", "unread" to "1", "limit" to "10"))
                    .emails.orEmpty()
            } catch (e: ApiException) {
                // Signed out on the server: the app asks to sign in when opened
                return if (e.status == 401) Result.success() else Result.retry()
            } catch (e: IOException) {
                return Result.retry()
            }

            val prefs = prefs(context)
            val known = prefs.getLong(KEY_NEWEST, -1)
            val newest = unread.maxOfOrNull { arrival(it) } ?: 0L
            if (newest > known) prefs.edit().putLong(KEY_NEWEST, newest).apply()
            if (known < 0 || foreground || !permitted(context)) return Result.success()

            announce(context, unread.filter { arrival(it) > known })
            return Result.success()
        }
    }

    private fun arrival(e: Email): Long = try {
        OffsetDateTime.parse(e.receivedAt).toInstant().toEpochMilli()
    } catch (_: Exception) {
        0
    }

    private fun announce(context: Context, arrived: List<Email>) {
        if (arrived.isEmpty()) return
        val manager = context.getSystemService(NotificationManager::class.java)
        manager.createNotificationChannel(
            NotificationChannel(CHANNEL, "New mail", NotificationManager.IMPORTANCE_DEFAULT).apply {
                description = "A notification when mail arrives in your inbox"
            },
        )
        val open = PendingIntent.getActivity(
            context, 0,
            Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val notifications = NotificationManagerCompat.from(context)
        fun base() = NotificationCompat.Builder(context, CHANNEL)
            .setSmallIcon(R.drawable.ic_notification)
            .setContentIntent(open)
            .setAutoCancel(true)
            .setGroup(WORK)
            .setCategory(NotificationCompat.CATEGORY_EMAIL)
            // The lock screen says only that mail came, not from whom
            .setVisibility(NotificationCompat.VISIBILITY_PRIVATE)
            .setPublicVersion(
                NotificationCompat.Builder(context, CHANNEL)
                    .setSmallIcon(R.drawable.ic_notification)
                    .setContentTitle("New mail")
                    .build(),
            )
        try {
            for (e in arrived.take(5)) {
                val from = Addresses.displayName(e.sender).ifBlank { "New message" }
                notifications.notify(
                    e.id.hashCode(),
                    base().setContentTitle(from).setContentText(e.subject.ifBlank { "(no subject)" }).build(),
                )
            }
            if (arrived.size > 1) {
                notifications.notify(
                    WORK.hashCode(),
                    base().setContentTitle("${arrived.size} new messages").setGroupSummary(true).build(),
                )
            }
        } catch (_: SecurityException) {
            // Permission taken away since the check
        }
    }
}
