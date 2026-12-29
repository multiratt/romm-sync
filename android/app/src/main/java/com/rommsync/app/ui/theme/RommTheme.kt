package com.rommsync.app.ui.theme

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

object RommColors {
    val Background = Color(0xFF0F1117)
    val Surface = Color(0xFF171B26)
    val SurfaceVariant = Color(0xFF212737)
    val Primary = Color(0xFF5B8CFF)
    val OnPrimary = Color(0xFFFFFFFF)
    val Secondary = Color(0xFF38BDF8)
    val TextPrimary = Color(0xFFF3F4F6)
    val TextMuted = Color(0xFF9CA3AF)
    val Border = Color(0xFF2D3548)

    // Unified sync badge palette matching ROCKNIX
    val BadgeSync = Color(0xFF10B981)
    val BadgeServer = Color(0xFF3B82F6)
    val BadgeLocal = Color(0xFFF59E0B)
    val BadgeQueue = Color(0xFFF97316)
    val BadgeConflict = Color(0xFFEF4444)
    val BadgeOther = Color(0xFF0EA5E9)
    val BadgeOffline = Color(0xFF6B7280)
}

private val DarkScheme = darkColorScheme(
    primary = RommColors.Primary,
    onPrimary = RommColors.OnPrimary,
    secondary = RommColors.Secondary,
    background = RommColors.Background,
    surface = RommColors.Surface,
    surfaceVariant = RommColors.SurfaceVariant,
    onBackground = RommColors.TextPrimary,
    onSurface = RommColors.TextPrimary,
    onSurfaceVariant = RommColors.TextMuted,
    error = RommColors.BadgeConflict,
)

@Composable
fun RommSyncTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = DarkScheme,
        typography = Typography(),
        content = content,
    )
}
