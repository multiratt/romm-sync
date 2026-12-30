package com.rommsync.app.platform

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.IBinder
import androidx.core.app.NotificationCompat
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import com.rommsync.app.MainActivity
import com.rommsync.app.data.RommCoreRepository

class GameSessionSyncService : Service() {
    private val serviceScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var pollJob: Job? = null

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_STOP -> {
                pollJob?.cancel()
                stopForeground(STOP_FOREGROUND_REMOVE)
                stopSelf()
                return START_NOT_STICKY
            }
            else -> {
                val sessionId = intent?.getStringExtra(EXTRA_SESSION_ID).orEmpty()
                val romName = intent?.getStringExtra(EXTRA_ROM_NAME).orEmpty().ifBlank { "Game" }
                if (sessionId.isBlank()) {
                    stopSelf()
                    return START_NOT_STICKY
                }
                ensureChannel()
                startForeground(NOTIFICATION_ID, buildNotification("RomM-Sync: Live Sync Active", "Playing $romName"))
                startPolling(sessionId, romName)
                return START_STICKY
            }
        }
    }

    private fun startPolling(sessionId: String, romName: String) {
        pollJob?.cancel()
        pollJob = serviceScope.launch {
            var totalUploads = 0
            var pollDelayMs = 8_000L
            while (isActive) {
                delay(pollDelayMs)
                val res = runCatching { RommCoreRepository.pollActiveSession(sessionId) }.getOrNull() ?: continue
                if (!res.active) break
                val ups = res.uploadedSaves + res.uploadedStates
                pollDelayMs = if (ups > 0) 5_000L else 10_000L
                if (ups > 0 || res.queued > 0) {
                    totalUploads += ups
                    val detail = when {
                        res.error.isNotBlank() -> "$romName · Sync warning: ${res.error}"
                        !res.online -> "$romName · Offline (${res.queued} queued)"
                        else -> "$romName · Synced $totalUploads file(s)"
                    }
                    getSystemService(NotificationManager::class.java)
                        ?.notify(NOTIFICATION_ID, buildNotification("RomM-Sync: Live Sync Active", detail))
                }
            }
        }
    }

    private fun ensureChannel() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val mgr = getSystemService(NotificationManager::class.java) ?: return
            if (mgr.getNotificationChannel(CHANNEL_ID) == null) {
                mgr.createNotificationChannel(
                    NotificationChannel(CHANNEL_ID, "Live Game Sync", NotificationManager.IMPORTANCE_LOW).apply {
                        description = "Watches RetroArch saves and states while playing"
                    }
                )
            }
        }
    }

    private fun buildNotification(title: String, content: String): Notification {
        val openIntent = Intent(this, MainActivity::class.java).apply {
            flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
        }
        val pi = PendingIntent.getActivity(
            this,
            0,
            openIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        return NotificationCompat.Builder(this, CHANNEL_ID)
            .setSmallIcon(android.R.drawable.stat_notify_sync)
            .setContentTitle(title)
            .setContentText(content)
            .setContentIntent(pi)
            .setOngoing(true)
            .setSilent(true)
            .build()
    }

    override fun onDestroy() {
        pollJob?.cancel()
        serviceScope.cancel()
        super.onDestroy()
    }

    companion object {
        private const val CHANNEL_ID = "rommsync_live_sync"
        private const val NOTIFICATION_ID = 4102
        const val ACTION_START = "com.rommsync.app.START_LIVE_SYNC"
        const val ACTION_STOP = "com.rommsync.app.STOP_LIVE_SYNC"
        const val EXTRA_SESSION_ID = "session_id"
        const val EXTRA_ROM_NAME = "rom_name"

        fun start(context: Context, sessionId: String, romName: String) {
            val intent = Intent(context, GameSessionSyncService::class.java).apply {
                action = ACTION_START
                putExtra(EXTRA_SESSION_ID, sessionId)
                putExtra(EXTRA_ROM_NAME, romName)
            }
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                context.startForegroundService(intent)
            } else {
                context.startService(intent)
            }
        }

        fun stop(context: Context) {
            val intent = Intent(context, GameSessionSyncService::class.java).apply {
                action = ACTION_STOP
            }
            context.stopService(intent)
        }
    }
}
