package com.rommsync.app.ui.screens

import androidx.compose.ui.res.vectorResource
import com.rommsync.app.R

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Search
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.rommsync.app.data.PlatformDTO
import com.rommsync.app.ui.components.SyncBadgePill
import com.rommsync.app.ui.components.platformVisual
import com.rommsync.app.ui.theme.RommColors

private data class HomeTile(
    val key: String,
    val title: String,
    val subtitle: String,
    val badge: String = "",
    val icon: ImageVector? = null,
    val monogram: String? = null,
    val tint: Color,
    val onClick: () -> Unit,
)

private fun platformVisual(p: PlatformDTO): Pair<String, Color> =
    platformVisual(platformDir = p.platformDir, platformSlug = p.slug, platformName = p.name)

@Composable
fun HomeScreen(
    platforms: List<PlatformDTO>,
    recentCount: Int,
    downloadedCount: Int,
    homeLayout: String,
    isLandscape: Boolean,
    onOpenRecent: () -> Unit,
    onOpenSearch: () -> Unit,
    onOpenDownloads: () -> Unit,
    onOpenSettings: () -> Unit,
    onOpenPlatform: (PlatformDTO) -> Unit,
) {
    val recentIcon = ImageVector.vectorResource(R.drawable.ic_history)
    val downloadIcon = ImageVector.vectorResource(R.drawable.ic_download_done)
    val tiles = androidx.compose.runtime.remember(platforms, recentCount, downloadedCount, recentIcon, downloadIcon) {
        buildList {
            add(HomeTile("__recent", "Recent Play", "$recentCount game(s)", icon = recentIcon, tint = RommColors.BadgeOther, onClick = onOpenRecent))
            add(HomeTile("__search", "Search ROMs", "All platforms", icon = Icons.Default.Search, tint = RommColors.Primary, onClick = onOpenSearch))
            platforms.forEach { p ->
                val romWord = if (p.romCount == 1) "1 ROM" else "${p.romCount} ROMs"
                val sub = if (p.downloadedCount > 0) "$romWord · ${p.downloadedCount} local" else romWord
                val badge = when {
                    p.pendingCount > 0 -> "${p.pendingCount} QUEUE"
                    p.downloadedCount > 0 -> "${p.downloadedCount} LOCAL"
                    else -> romWord
                }
                val (abbr, color) = platformVisual(p)
                add(HomeTile("plat_${p.id}", p.name, sub, badge = badge, monogram = abbr, tint = color) { onOpenPlatform(p) })
            }
            add(HomeTile("__downloads", "Downloads", "$downloadedCount local", icon = downloadIcon, tint = RommColors.BadgeLocal, onClick = onOpenDownloads))
            add(HomeTile("__settings", "Settings", "Sync, BIOS & App", badge = "", icon = Icons.Default.Settings, tint = RommColors.TextMuted, onClick = onOpenSettings))
        }
    }

    if (homeLayout == "list") {
        LazyColumn(
            modifier = Modifier.fillMaxSize(),
            contentPadding = PaddingValues(12.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            items(tiles, key = { it.key }) { tile ->
                Card(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clickable(onClick = tile.onClick),
                    colors = CardDefaults.cardColors(containerColor = RommColors.Surface),
                    border = BorderStroke(1.dp, RommColors.Border),
                    shape = RoundedCornerShape(12.dp),
                ) {
                    Row(
                        modifier = Modifier.padding(12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.SpaceBetween,
                        ) {
                            TileBadgeIcon(tile)
                            if (tile.badge.isNotBlank()) {
                                SyncBadgePill(tile.badge)
                            }
                        }
                        Spacer(Modifier.width(12.dp))
                        Column(modifier = Modifier.weight(1f)) {
                            Text(tile.title, color = RommColors.TextPrimary, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Text(tile.subtitle, color = RommColors.TextMuted, style = MaterialTheme.typography.bodySmall)
                        }
                        if (tile.badge.isNotBlank()) {
                            Spacer(Modifier.width(8.dp))
                            SyncBadgePill(tile.badge)
                        }
                    }
                }
            }
        }
    } else {
        val cols = if (isLandscape) 4 else 2
        LazyVerticalGrid(
            columns = GridCells.Fixed(cols),
            modifier = Modifier.fillMaxSize(),
            contentPadding = PaddingValues(12.dp),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            items(tiles, key = { it.key }) { tile ->
                Card(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(if (isLandscape) 128.dp else 124.dp)
                        .clickable(onClick = tile.onClick),
                    colors = CardDefaults.cardColors(containerColor = RommColors.Surface),
                    border = BorderStroke(1.dp, RommColors.Border),
                    shape = RoundedCornerShape(14.dp),
                ) {
                    Column(
                        modifier = Modifier.fillMaxSize().padding(12.dp),
                        verticalArrangement = Arrangement.SpaceBetween,
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.SpaceBetween,
                        ) {
                            TileBadgeIcon(tile)
                            if (tile.badge.isNotBlank()) {
                                SyncBadgePill(tile.badge)
                            }
                        }
                        Column {
                            Text(
                                tile.title,
                                color = RommColors.TextPrimary,
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 2,
                                overflow = TextOverflow.Ellipsis,
                            )
                            Text(
                                tile.subtitle,
                                color = RommColors.TextMuted,
                                style = MaterialTheme.typography.labelSmall,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun TileBadgeIcon(tile: HomeTile) {
    if (tile.monogram != null) {
        Box(
            modifier = Modifier
                .size(width = 48.dp, height = 32.dp)
                .clip(RoundedCornerShape(8.dp))
                .background(tile.tint.copy(alpha = 0.22f)),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = tile.monogram,
                color = tile.tint,
                fontWeight = FontWeight.ExtraBold,
                fontSize = 12.sp,
                maxLines = 1,
                softWrap = false,
            )
        }
    } else if (tile.icon != null) {
        Icon(tile.icon, contentDescription = tile.title, tint = tile.tint, modifier = Modifier.size(28.dp))
    }
}
