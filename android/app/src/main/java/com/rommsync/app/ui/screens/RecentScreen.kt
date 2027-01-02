package com.rommsync.app.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.rommsync.app.data.RecentGameDTO
import com.rommsync.app.ui.components.CoverImage
import com.rommsync.app.ui.components.PlatformBadgePill
import com.rommsync.app.ui.components.SyncBadgePill
import com.rommsync.app.ui.components.formatTimestamp
import com.rommsync.app.ui.components.playActionLabel
import com.rommsync.app.ui.theme.RommColors
import com.rommsync.app.viewmodel.DownloadProgressState

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun RecentScreen(
    entries: List<RecentGameDTO>,
    playButtonMode: String,
    deviceName: String = "",
    downloadProgress: DownloadProgressState?,
    isLandscape: Boolean,
    loading: Boolean = false,
    errorMessage: String? = null,
    onRefresh: () -> Unit = {},
    onOpenGame: (Int) -> Unit,
    onContinuePlay: (RecentGameDTO) -> Unit,
) {
    var selectedRomId by remember { mutableIntStateOf(entries.firstOrNull()?.romId ?: 0) }
    val selected = entries.firstOrNull { it.romId == selectedRomId } ?: entries.firstOrNull()

    Column(modifier = Modifier.fillMaxSize()) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(
                "Recent Play (${entries.size})",
                color = RommColors.TextPrimary,
                fontWeight = FontWeight.SemiBold,
                style = MaterialTheme.typography.titleSmall,
            )
            IconButton(
                onClick = onRefresh,
                enabled = !loading,
                modifier = Modifier.size(34.dp),
            ) {
                Icon(Icons.Default.Refresh, contentDescription = "Refresh Recent Play", tint = RommColors.Primary, modifier = Modifier.size(20.dp))
            }
        }
        if (loading) {
            LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
        }
        if (!errorMessage.isNullOrBlank()) {
            Surface(
                color = RommColors.BadgeConflict.copy(alpha = 0.14f),
                shape = RoundedCornerShape(8.dp),
                modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Text(
                        errorMessage,
                        color = RommColors.BadgeConflict,
                        style = MaterialTheme.typography.bodySmall,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f).padding(end = 8.dp),
                    )
                    OutlinedButton(
                        onClick = onRefresh,
                        enabled = !loading,
                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                        modifier = Modifier.heightIn(min = 32.dp),
                    ) {
                        Text("Retry", maxLines = 1, softWrap = false)
                    }
                }
            }
        }

        if (selected == null) {
            Box(modifier = Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
                Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(
                        if (loading) "Loading recent games..." else "No recent games yet.",
                        color = RommColors.TextMuted,
                    )
                    if (!loading) {
                        OutlinedButton(onClick = onRefresh) {
                            Text("Refresh")
                        }
                    }
                }
            }
            return@Column
        }

        if (isLandscape) {
            Row(modifier = Modifier.weight(1f).fillMaxWidth()) {
                LazyColumn(
                    modifier = Modifier.weight(0.60f).fillMaxHeight(),
                    contentPadding = PaddingValues(10.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    items(entries, key = { it.romId }) { item ->
                        RecentCard(
                            item = item,
                            highlighted = selected.romId == item.romId,
                            coverSizeDp = 52,
                            deviceName = deviceName,
                            onClick = { selectedRomId = item.romId },
                        )
                    }
                }
                Column(
                    modifier = Modifier
                        .weight(0.40f)
                        .fillMaxHeight()
                        .verticalScroll(rememberScrollState())
                        .padding(14.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    CoverImage(
                        localPath = selected.localCover,
                        remoteUrl = selected.coverUrl,
                        contentDescription = selected.romName,
                        modifier = Modifier.fillMaxWidth().height(200.dp).clip(RoundedCornerShape(12.dp)),
                    )
                    Text(selected.romName, color = RommColors.TextPrimary, fontWeight = FontWeight.Bold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(5.dp),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        PlatformBadgePill(selected.platformName.uppercase(), platformDir = selected.platformDir, platformSlug = selected.platformSlug, platformName = selected.platformName)
                        SyncBadgePill(selected.badge)
                    }
                    Text(
                        "Last played: ${formatTimestamp(selected.lastPlayedMs)}\nDevice: ${selected.sourceDevice.ifBlank { deviceName.ifBlank { "This Device" } }}",
                        color = RommColors.TextMuted,
                        style = MaterialTheme.typography.bodySmall,
                    )
                    val activeDl = downloadProgress?.takeIf { it.romId == selected.romId }
                    val dlPct = activeDl?.let { if (it.fraction >= 0f) "Downloading ${(it.fraction * 100f).toInt()}%" else "Downloading..." }
                    Button(
                        onClick = { onContinuePlay(selected) },
                        enabled = activeDl == null,
                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 10.dp),
                        modifier = Modifier.fillMaxWidth().heightIn(min = 46.dp),
                    ) {
                        Text(
                            dlPct ?: playActionLabel(if (selected.downloaded) "Continue Playing" else "Download & Play", playButtonMode),
                            textAlign = TextAlign.Center,
                        )
                    }
                    if (activeDl != null) {
                        if (activeDl.fraction >= 0f) {
                            LinearProgressIndicator(progress = { activeDl.fraction }, modifier = Modifier.fillMaxWidth())
                        } else {
                            LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
                        }
                    }
                    OutlinedButton(
                        onClick = { onOpenGame(selected.romId) },
                        modifier = Modifier.fillMaxWidth().heightIn(min = 44.dp),
                    ) {
                        Text("Game Details")
                    }
                }
            }
        } else {
            LazyColumn(
                modifier = Modifier.weight(1f).fillMaxWidth(),
                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                items(entries, key = { it.romId }) { item ->
                    RecentCard(
                        item = item,
                        highlighted = selected.romId == item.romId,
                        coverSizeDp = 48,
                        deviceName = deviceName,
                        onClick = { selectedRomId = item.romId },
                    )
                }
            }
            // Pinned compact action bar for the selected game (zero inline button overflow)
            Surface(
                color = RommColors.Surface,
                tonalElevation = 4.dp,
                shadowElevation = 6.dp,
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(
                    modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 8.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            selected.romName,
                            color = RommColors.TextPrimary,
                            fontWeight = FontWeight.SemiBold,
                            style = MaterialTheme.typography.bodyMedium,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f),
                        )
                    }
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        val activeDlP = downloadProgress?.takeIf { it.romId == selected.romId }
                        val dlPctP = activeDlP?.let { if (it.fraction >= 0f) "Downloading ${(it.fraction * 100f).toInt()}%" else "Downloading..." }
                        Button(
                            onClick = { onContinuePlay(selected) },
                            enabled = activeDlP == null,
                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                            modifier = Modifier.weight(1f).heightIn(min = 42.dp),
                        ) {
                            Text(
                                dlPctP ?: playActionLabel(if (selected.downloaded) "Continue Playing" else "Download & Play", playButtonMode),
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                softWrap = false,
                            )
                        }
                        OutlinedButton(
                            onClick = { onOpenGame(selected.romId) },
                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                            modifier = Modifier.heightIn(min = 42.dp),
                        ) {
                            Text("Details", maxLines = 1, softWrap = false)
                        }
                    }
                    val activeDlBar = downloadProgress?.takeIf { it.romId == selected.romId }
                    if (activeDlBar != null) {
                        if (activeDlBar.fraction >= 0f) {
                            LinearProgressIndicator(progress = { activeDlBar.fraction }, modifier = Modifier.fillMaxWidth())
                        } else {
                            LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun RecentCard(
    item: RecentGameDTO,
    highlighted: Boolean,
    coverSizeDp: Int,
    deviceName: String = "",
    onClick: () -> Unit,
) {
    Card(
        modifier = Modifier.fillMaxWidth().clickable(onClick = onClick),
        colors = CardDefaults.cardColors(containerColor = if (highlighted) RommColors.SurfaceVariant else RommColors.Surface),
        border = BorderStroke(if (highlighted) 1.5.dp else 1.dp, if (highlighted) RommColors.Primary else RommColors.Border),
        shape = RoundedCornerShape(10.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            CoverImage(
                localPath = item.localCover,
                remoteUrl = item.coverUrl,
                contentDescription = item.romName,
                modifier = Modifier.size(coverSizeDp.dp).clip(RoundedCornerShape(6.dp)),
            )
            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(
                    item.romName,
                    color = RommColors.TextPrimary,
                    fontWeight = FontWeight.SemiBold,
                    style = MaterialTheme.typography.bodyMedium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    PlatformBadgePill(item.platformName.uppercase(), platformDir = item.platformDir, platformSlug = item.platformSlug, platformName = item.platformName)
                    SyncBadgePill(item.badge)
                }
                Text(
                    "${formatTimestamp(item.lastPlayedMs)} · ${item.sourceDevice.ifBlank { deviceName.ifBlank { "This Device" } }}",
                    color = if (item.isLocalDevice) RommColors.TextMuted else RommColors.Primary,
                    style = MaterialTheme.typography.labelSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}
