package com.rommsync.app.ui.components

import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.vectorResource
import com.rommsync.app.R

import android.content.Context
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.Lifecycle
import androidx.compose.runtime.DisposableEffect
import android.content.IntentFilter
import android.content.Intent
import android.content.BroadcastReceiver
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil.compose.AsyncImage
import coil.request.ImageRequest
import kotlinx.coroutines.delay
import com.rommsync.app.data.RommCoreRepository
import com.rommsync.app.platform.DeviceInfoHelper
import com.rommsync.app.ui.theme.RommColors
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

fun badgeColor(label: String): Color = when {
    label.uppercase() in setOf("SYNC", "SYNCED", "MATCH", "IN RETROARCH", "IN RA", "READY", "UP TO DATE", "NOT REQUIRED") -> RommColors.BadgeSync
    label.uppercase() == "SYNCING" -> RommColors.Primary
    label.uppercase() in setOf("SERVER", "SERVER ONLY", "SERVER NEWER", "DOWNLOADED", "CLOUD", "UPDATE") -> RommColors.BadgeServer
    label.uppercase() in setOf("LOCAL", "LOCAL ONLY", "LOCAL NEWER", "VER DIFF", "PARTIAL", "HLE FALLBACK", "UNVERIFIED") || label.uppercase().endsWith(" LOCAL") -> RommColors.BadgeLocal
    label.uppercase() in setOf("QUEUE", "QUEUED") || label.uppercase().endsWith(" QUEUE") || label.uppercase().endsWith(" QUEUED") -> RommColors.BadgeQueue
    label.uppercase() in setOf("CONFLICT", "MISSING", "BIOS DIFF", "CORE MISSING") -> RommColors.BadgeConflict
    label.uppercase() == "OTHER" -> RommColors.BadgeOther
    label.uppercase().endsWith(" ROMS") || label.uppercase().endsWith(" ROM") -> RommColors.TextMuted
    else -> RommColors.BadgeOffline
}

fun playModeShortLabel(playButtonMode: String): String = when (playButtonMode) {
    "latest_state_all" -> "Latest State"
    "latest_state_local" -> "Local State"
    else -> "Sync Save"
}

fun playActionLabel(prefix: String, playButtonMode: String): String =
    "$prefix (${playModeShortLabel(playButtonMode)})"

@Composable
fun SyncBadgePill(label: String, modifier: Modifier = Modifier, overrideColor: Color? = null) {
    val clean = label.trim().ifBlank { return }
    val color = overrideColor ?: badgeColor(clean)
    Box(
        modifier = modifier
            .clip(RoundedCornerShape(6.dp))
            .background(color.copy(alpha = 0.2f))
            .border(1.dp, color.copy(alpha = 0.65f), RoundedCornerShape(6.dp))
            .padding(horizontal = 7.dp, vertical = 2.dp),
    ) {
        Text(
            text = clean,
            color = color,
            fontSize = 10.sp,
            fontWeight = FontWeight.Bold,
            maxLines = 1,
            softWrap = false,
        )
    }
}

fun platformVisual(platformDir: String = "", platformSlug: String = "", platformName: String = ""): Pair<String, Color> {
    val rawSlug = platformDir.ifBlank { platformSlug }.trim().lowercase()
    val rawName = platformName.trim().lowercase()
    val slug = when {
        rawSlug.isNotBlank() -> rawSlug
        rawName.contains("game boy advance") || rawName == "gba" -> "gba"
        rawName.contains("game boy color") || rawName == "gbc" -> "gbc"
        rawName.contains("game boy") || rawName == "gb" -> "gb"
        rawName.contains("super nintendo") || rawName.contains("super famicom") || rawName == "snes" -> "snes"
        rawName == "nes" || rawName.contains("nintendo entertainment") || rawName.contains("famicom") -> "nes"
        rawName.contains("nintendo 64") || rawName == "n64" -> "n64"
        rawName.contains("nintendo ds") || rawName == "nds" -> "nds"
        rawName.contains("3ds") -> "3ds"
        rawName.contains("playstation 2") || rawName == "ps2" -> "ps2"
        rawName.contains("playstation portable") || rawName.contains("psp") -> "psp"
        rawName.contains("ps vita") || rawName.contains("psvita") || rawName == "vita" -> "psvita"
        rawName.contains("playstation") || rawName == "psx" || rawName == "ps1" -> "psx"
        rawName.contains("mega drive") || rawName.contains("genesis") -> "megadrive"
        rawName.contains("master system") || rawName == "sms" -> "mastersystem"
        rawName.contains("game gear") -> "gamegear"
        rawName.contains("dreamcast") -> "dreamcast"
        rawName.contains("saturn") -> "saturn"
        rawName.contains("gamecube") -> "gamecube"
        rawName.contains("wii") -> "wii"
        rawName.contains("switch") -> "switch"
        rawName.contains("pc engine") || rawName.contains("turbografx") || rawName == "pce" -> "pcengine"
        rawName.contains("neo geo pocket") || rawName == "ngp" || rawName == "ngpc" -> "ngp"
        rawName.contains("neo geo") || rawName == "neogeo" -> "neogeo"
        rawName.contains("arcade") || rawName.contains("mame") || rawName.contains("fbneo") -> "arcade"
        rawName.contains("atari") -> "atari"
        rawName.contains("wonderswan") -> "wonderswan"
        rawName.contains("pico-8") || rawName == "pico8" -> "pico-8"
        else -> ""
    }
    return when {
        slug == "gba" -> "GBA" to Color(0xFF7C3AED)
        slug == "gbc" -> "GBC" to Color(0xFFEC4899)
        slug == "gb" -> "GB" to Color(0xFF65A30D)
        slug == "snes" || slug == "sfam" -> "SNES" to Color(0xFF6366F1)
        slug == "nes" || slug == "famicom" || slug == "fds" -> "NES" to Color(0xFFDC2626)
        slug == "n64" -> "N64" to Color(0xFF16A34A)
        slug == "nds" -> "NDS" to Color(0xFF0EA5E9)
        slug == "3ds" -> "3DS" to Color(0xFFE11D48)
        slug == "psx" || slug == "ps1" -> "PS1" to Color(0xFF2563EB)
        slug == "ps2" -> "PS2" to Color(0xFF1D4ED8)
        slug == "psp" || slug == "psp-minis" || slug.startsWith("psp") -> "PSP" to Color(0xFF3B82F6)
        slug == "psvita" || slug == "vita" -> "VITA" to Color(0xFF0284C7)
        slug == "megadrive" || slug == "genesis" -> "MD" to Color(0xFF0D9488)
        slug == "mastersystem" || slug == "sms" -> "SMS" to Color(0xFF14B8A6)
        slug == "gamegear" -> "GG" to Color(0xFFF59E0B)
        slug == "dreamcast" || slug == "dc" -> "DC" to Color(0xFFEA580C)
        slug == "saturn" -> "SAT" to Color(0xFF4F46E5)
        slug == "gamecube" || slug == "gc" -> "GCN" to Color(0xFF8B5CF6)
        slug == "wii" -> "WII" to Color(0xFF38BDF8)
        slug == "switch" -> "SW" to Color(0xFFEF4444)
        slug.contains("pcengine") || slug == "tg16" -> "PCE" to Color(0xFFF97316)
        slug == "neogeo" || slug == "neocd" -> "NEO" to Color(0xFFD97706)
        slug == "arcade" || slug == "mame" || slug == "fbneo" -> "ARC" to Color(0xFFEAB308)
        slug.startsWith("atari") -> "ATR" to Color(0xFFB45309)
        slug.startsWith("wonderswan") -> "WS" to Color(0xFF06B6D4)
        slug == "ngp" || slug == "ngpc" -> "NGP" to Color(0xFF10B981)
        slug == "pico-8" -> "P8" to Color(0xFFF43F5E)
        else -> {
            val words = platformName.trim().split(Regex("\\s+")).filter { it.isNotBlank() }
            val abbr = when {
                words.size >= 2 -> words.take(3).joinToString("") { it.first().uppercaseChar().toString() }
                slug.isNotBlank() -> slug.replace(Regex("[^a-z0-9]"), "").uppercase().take(4)
                else -> platformName.uppercase().take(4)
            }.ifBlank { "EMU" }
            val palette = listOf(
                Color(0xFF2563EB), Color(0xFF7C3AED), Color(0xFF0D9488),
                Color(0xFFEA580C), Color(0xFFDB2777), Color(0xFF059669),
            )
            val key = slug.ifBlank { rawName }
            val color = palette[(key.hashCode() and 0x7FFFFFFF) % palette.size]
            abbr to color
        }
    }
}

@Composable
fun PlatformBadgePill(
    label: String,
    platformDir: String = "",
    platformSlug: String = "",
    platformName: String = "",
    modifier: Modifier = Modifier,
) {
    val clean = label.trim().ifBlank { return }
    val (_, color) = platformVisual(
        platformDir = platformDir,
        platformSlug = platformSlug,
        platformName = platformName.ifBlank { clean },
    )
    Box(
        modifier = modifier
            .clip(RoundedCornerShape(6.dp))
            .background(color.copy(alpha = 0.22f))
            .border(1.dp, color.copy(alpha = 0.65f), RoundedCornerShape(6.dp))
            .padding(horizontal = 7.dp, vertical = 2.dp),
    ) {
        Text(
            text = clean,
            color = color,
            fontSize = 10.sp,
            fontWeight = FontWeight.Bold,
            maxLines = 1,
            softWrap = false,
        )
    }
}

/**
 * Shortens verbose manufacturer prefixes in device names inside save/state summary lines
 * (e.g. "Brand Galaxy X1" -> "X1", "Brand Handheld A" -> "Handheld A")
 * so the summary row stays on a single clean line without truncating.
 */
fun compactDeviceName(name: String): String {
    var out = name.trim()
    val prefixes = listOf(
        "Samsung Galaxy ",
        "Samsung ",
        "Anbernic ",
        "Google ",
        "Apple ",
        "Xiaomi ",
        "OnePlus ",
    )
    for (p in prefixes) {
        if (out.startsWith(p, ignoreCase = true) && out.length > p.length) {
            val rest = out.substring(p.length).trim()
            // Keep full label when server stored a pre-truncated prefix like "Samsung Galaxy S2…".
            if ((rest.endsWith("…") || rest.endsWith("...")) && rest.length <= 5) {
                break
            }
            out = rest
            break
        }
    }
    return out
}

fun compactSummaryLine(line: String): String {
    val parts = line.split(" · ")
    if (parts.size < 2) return compactDeviceName(line)
    val last = compactDeviceName(parts.last())
    return (parts.dropLast(1) + last).joinToString(" · ")
}

@Composable
fun HeaderStatusBar(
    title: String,
    online: Boolean,
    conflictCount: Int,
    pendingCount: Int,
    showClock: Boolean,
    showBattery: Boolean,
    onSyncClick: () -> Unit,
    onConflictsClick: () -> Unit,
    modifier: Modifier = Modifier,
    isSyncing: Boolean = false,
    onQueueClick: (() -> Unit)? = null,
) {
    val context: Context = LocalContext.current
    var clock by remember { mutableStateOf(DeviceInfoHelper.formattedClock()) }
    var battery by remember { mutableStateOf(DeviceInfoHelper.batteryPercent(context)) }
    var charging by remember { mutableStateOf(DeviceInfoHelper.isCharging(context)) }

    val lifecycleOwner = LocalLifecycleOwner.current
    DisposableEffect(lifecycleOwner, showClock, showBattery) {
        if (!showClock && !showBattery) {
            onDispose { }
        } else {
            val receiver = object : BroadcastReceiver() {
                override fun onReceive(ctx: Context?, intent: Intent?) {
                    when (intent?.action) {
                        Intent.ACTION_TIME_TICK -> clock = DeviceInfoHelper.formattedClock()
                        Intent.ACTION_BATTERY_CHANGED -> {
                            battery = DeviceInfoHelper.batteryPercent(context)
                            charging = DeviceInfoHelper.isCharging(context)
                        }
                    }
                }
            }
            var registered = false
            fun refreshAndRegister() {
                if (showClock) clock = DeviceInfoHelper.formattedClock()
                if (showBattery) {
                    battery = DeviceInfoHelper.batteryPercent(context)
                    charging = DeviceInfoHelper.isCharging(context)
                }
                if (!registered) {
                    val filter = IntentFilter().apply {
                        if (showClock) addAction(Intent.ACTION_TIME_TICK)
                        if (showBattery) addAction(Intent.ACTION_BATTERY_CHANGED)
                    }
                    runCatching { context.registerReceiver(receiver, filter) }
                    registered = true
                }
            }
            fun unregisterSafe() {
                if (registered) {
                    runCatching { context.unregisterReceiver(receiver) }
                    registered = false
                }
            }
            val observer = LifecycleEventObserver { _, event ->
                when (event) {
                    Lifecycle.Event.ON_START -> refreshAndRegister()
                    Lifecycle.Event.ON_STOP -> unregisterSafe()
                    else -> Unit
                }
            }
            lifecycleOwner.lifecycle.addObserver(observer)
            if (lifecycleOwner.lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)) {
                refreshAndRegister()
            }
            onDispose {
                lifecycleOwner.lifecycle.removeObserver(observer)
                unregisterSafe()
            }
        }
    }

    Row(
        modifier = modifier
            .fillMaxWidth()
            .background(RommColors.Surface)
            .padding(horizontal = 12.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = title,
            style = MaterialTheme.typography.titleMedium,
            fontWeight = FontWeight.Bold,
            color = RommColors.TextPrimary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        if (conflictCount > 0) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(3.dp),
                modifier = Modifier
                    .clip(RoundedCornerShape(8.dp))
                    .background(RommColors.BadgeConflict.copy(alpha = 0.2f))
                    .clickable(onClick = onConflictsClick)
                    .padding(horizontal = 6.dp, vertical = 3.dp),
            ) {
                Icon(Icons.Default.Warning, contentDescription = "Conflicts", tint = RommColors.BadgeConflict, modifier = Modifier.size(12.dp))
                Text("C:$conflictCount", color = RommColors.BadgeConflict, fontWeight = FontWeight.Bold, fontSize = 10.sp, maxLines = 1, softWrap = false)
            }
            Spacer(Modifier.width(6.dp))
        }
        if (isSyncing) {
            SyncBadgePill("SYNCING")
            Spacer(Modifier.width(6.dp))
        }
        if (pendingCount > 0) {
            SyncBadgePill(
                label = "QUEUE $pendingCount",
                modifier = if (onQueueClick != null) Modifier.clip(RoundedCornerShape(6.dp)).clickable(onClick = onQueueClick) else Modifier,
            )
            Spacer(Modifier.width(6.dp))
        }
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
            modifier = Modifier
                .clip(RoundedCornerShape(8.dp))
                .background((if (online) RommColors.BadgeSync else RommColors.BadgeOffline).copy(alpha = 0.16f))
                .padding(horizontal = 7.dp, vertical = 3.dp),
        ) {
            Icon(
                imageVector = if (online) ImageVector.vectorResource(R.drawable.ic_cloud_done) else ImageVector.vectorResource(R.drawable.ic_cloud_off),
                contentDescription = if (online) "Online" else "Offline",
                tint = if (online) RommColors.BadgeSync else RommColors.BadgeOffline,
                modifier = Modifier.size(14.dp),
            )
            Text(
                text = if (online) "ON" else "OFF",
                color = if (online) RommColors.BadgeSync else RommColors.BadgeOffline,
                fontSize = 10.sp,
                fontWeight = FontWeight.Bold,
            )
        }
        IconButton(onClick = onSyncClick, modifier = Modifier.size(34.dp)) {
            Icon(Icons.Default.Refresh, contentDescription = "Sync Now", tint = RommColors.Primary, modifier = Modifier.size(20.dp))
        }
        if (showBattery && battery != null) {
            Icon(
                imageVector = if (charging) ImageVector.vectorResource(R.drawable.ic_battery_charging_full) else ImageVector.vectorResource(R.drawable.ic_battery_std),
                contentDescription = "Battery",
                tint = RommColors.TextMuted,
                modifier = Modifier.size(15.dp),
            )
            Text("$battery%", color = RommColors.TextMuted, fontSize = 11.sp, maxLines = 1, softWrap = false)
            Spacer(Modifier.width(6.dp))
        }
        if (showClock) {
            Text(clock, color = RommColors.TextPrimary, fontSize = 12.sp, fontWeight = FontWeight.SemiBold, maxLines = 1, softWrap = false)
        }
    }
}

@Composable
fun CoverImage(
    localPath: String,
    remoteUrl: String,
    contentDescription: String,
    modifier: Modifier = Modifier,
    contentScale: ContentScale = ContentScale.Fit,
) {
    val context = LocalContext.current
    val data: Any? = remember(localPath, remoteUrl) {
        when {
            localPath.isNotBlank() && File(localPath).exists() -> File(localPath)
            remoteUrl.isNotBlank() -> remoteUrl
            else -> null
        }
    }
    if (data == null) {
        Box(
            modifier = modifier
                .background(RommColors.SurfaceVariant),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = ImageVector.vectorResource(R.drawable.ic_sports_esports),
                contentDescription = contentDescription,
                tint = RommColors.TextMuted,
                modifier = Modifier.size(32.dp),
            )
        }
    } else {
        val imageRequest = remember(context, data) {
            ImageRequest.Builder(context)
                .data(data)
                .crossfade(150)
                .allowHardware(true)
                .build()
        }
        val imageLoader = remember(context) { RommCoreRepository.getImageLoader(context) }
        AsyncImage(
            model = imageRequest,
            imageLoader = imageLoader,
            contentDescription = contentDescription,
            contentScale = contentScale,
            modifier = modifier.background(RommColors.Background),
        )
    }
}

@Composable
fun ConfirmDialog(
    title: String,
    message: String,
    confirmText: String = "Confirm",
    dismissText: String = "Cancel",
    destructive: Boolean = false,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
) {
    AlertDialog(
        onDismissRequest = onDismiss,
        containerColor = RommColors.Surface,
        title = { Text(title, color = RommColors.TextPrimary, fontWeight = FontWeight.Bold) },
        text = { Text(message, color = RommColors.TextMuted) },
        confirmButton = {
            Button(
                onClick = onConfirm,
                colors = ButtonDefaults.buttonColors(
                    containerColor = if (destructive) RommColors.BadgeConflict else RommColors.Primary,
                ),
            ) {
                Text(confirmText)
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) {
                Text(dismissText, color = RommColors.TextMuted)
            }
        },
    )
}

fun formatTimestamp(ms: Long): String {
    if (ms <= 0L) return "Unknown date"
    return SimpleDateFormat("yyyy-MM-dd HH:mm", Locale.getDefault()).format(Date(ms))
}

fun formatBytes(bytes: Long): String {
    if (bytes <= 0L) return "0 B"
    val units = arrayOf("B", "KB", "MB", "GB")
    var value = bytes.toDouble()
    var idx = 0
    while (value >= 1024 && idx < units.lastIndex) {
        value /= 1024.0
        idx++
    }
    return if (idx == 0) "$bytes B" else String.format(Locale.US, "%.1f %s", value, units[idx])
}
