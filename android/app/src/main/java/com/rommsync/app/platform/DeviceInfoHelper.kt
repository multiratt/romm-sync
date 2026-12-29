package com.rommsync.app.platform

import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.os.BatteryManager
import android.os.Build
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

object DeviceInfoHelper {
    fun deviceName(): String {
        val model = Build.MODEL.orEmpty().trim()
        val mfg = Build.MANUFACTURER.orEmpty().trim()
        return when {
            model.isBlank() -> "Android Device"
            model.startsWith(mfg, ignoreCase = true) -> model
            else -> "${mfg.replaceFirstChar { it.uppercase() }} $model"
        }
    }

    fun batteryPercent(context: Context): Int? {
        val intent = context.registerReceiver(null, IntentFilter(Intent.ACTION_BATTERY_CHANGED)) ?: return null
        val level = intent.getIntExtra(BatteryManager.EXTRA_LEVEL, -1)
        val scale = intent.getIntExtra(BatteryManager.EXTRA_SCALE, -1)
        if (level < 0 || scale <= 0) return null
        return ((level * 100f) / scale.toFloat()).toInt().coerceIn(0, 100)
    }

    fun isCharging(context: Context): Boolean {
        val intent = context.registerReceiver(null, IntentFilter(Intent.ACTION_BATTERY_CHANGED)) ?: return false
        val status = intent.getIntExtra(BatteryManager.EXTRA_STATUS, -1)
        return status == BatteryManager.BATTERY_STATUS_CHARGING || status == BatteryManager.BATTERY_STATUS_FULL
    }

    fun formattedClock(): String {
        return SimpleDateFormat("HH:mm", Locale.getDefault()).format(Date())
    }
}
