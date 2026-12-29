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
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Delete
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.rommsync.app.data.RomSummaryDTO
import com.rommsync.app.ui.components.ConfirmDialog
import com.rommsync.app.ui.components.CoverImage
import com.rommsync.app.ui.components.PlatformBadgePill
import com.rommsync.app.ui.components.SyncBadgePill
import com.rommsync.app.ui.components.formatBytes
import com.rommsync.app.ui.theme.RommColors
import com.rommsync.app.viewmodel.DownloadProgressState

@Composable
fun DownloadsScreen(
    downloadedRoms: List<RomSummaryDTO>,
    downloadProgress: DownloadProgressState?,
    isLandscape: Boolean,
    onCancelDownload: () -> Unit,
    onOpenGame: (Int) -> Unit,
    onDeleteLocal: (romId: Int, deleteSaves: Boolean) -> Unit,
) {
    var pendingDelete by remember { mutableStateOf<RomSummaryDTO?>(null) }

    pendingDelete?.let { rom ->
        ConfirmDialog(
            title = "Remove Local ROM?",
            message = "Remove \"${rom.name}\" from this device? Server files and saves stay safe.",
            confirmText = "Remove",
            destructive = true,
            onConfirm = {
                pendingDelete = null
                onDeleteLocal(rom.id, false)
            },
            onDismiss = { pendingDelete = null },
        )
    }

    Column(modifier = Modifier.fillMaxSize().padding(horizontal = 10.dp, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (downloadProgress != null) {
            Card(modifier = Modifier.fillMaxWidth(), colors = CardDefaults.cardColors(containerColor = RommColors.SurfaceVariant)) {
                Column(modifier = Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
                        Column(modifier = Modifier.weight(1f)) {
                            Text(downloadProgress.romName, color = RommColors.TextPrimary, fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Text(downloadProgress.stage, color = RommColors.Primary, style = MaterialTheme.typography.bodySmall)
                        }
                        OutlinedButton(
                            onClick = onCancelDownload,
                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                            colors = ButtonDefaults.outlinedButtonColors(contentColor = RommColors.BadgeConflict),
                        ) {
                            Text("Cancel", maxLines = 1, softWrap = false)
                        }
                    }
                    if (downloadProgress.fraction >= 0f) {
                        LinearProgressIndicator(progress = { downloadProgress.fraction }, modifier = Modifier.fillMaxWidth())
                    } else {
                        LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
                    }
                    Text(downloadProgress.detail, color = RommColors.TextMuted, style = MaterialTheme.typography.labelSmall)
                }
            }
        }

        if (downloadedRoms.isEmpty()) {
            Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                Text("No local ROMs downloaded yet.", color = RommColors.TextMuted)
            }
        } else {
            LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(bottom = 10.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                items(downloadedRoms, key = { it.id }) { rom ->
                    DownloadedRomCard(
                        rom = rom,
                        isLandscape = isLandscape,
                        onOpen = { onOpenGame(rom.id) },
                        onRemove = { pendingDelete = rom },
                    )
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun DownloadedRomCard(
    rom: RomSummaryDTO,
    isLandscape: Boolean,
    onOpen: () -> Unit,
    onRemove: () -> Unit,
) {
    Card(
        modifier = Modifier.fillMaxWidth().clickable(onClick = onOpen),
        colors = CardDefaults.cardColors(containerColor = RommColors.Surface),
        border = BorderStroke(1.dp, RommColors.Border),
        shape = RoundedCornerShape(10.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            CoverImage(
                localPath = rom.localCover,
                remoteUrl = rom.coverUrl,
                contentDescription = rom.name,
                modifier = Modifier.size(48.dp).clip(RoundedCornerShape(6.dp)),
            )
            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                Text(
                    rom.name,
                    color = RommColors.TextPrimary,
                    fontWeight = FontWeight.SemiBold,
                    style = MaterialTheme.typography.bodyMedium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                    itemVerticalAlignment = Alignment.CenterVertically,
                verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    PlatformBadgePill(rom.platformName.ifBlank { rom.platformSlug }.uppercase(), platformDir = rom.platformDir, platformSlug = rom.platformSlug, platformName = rom.platformName)
                    SyncBadgePill("LOCAL")
                    if (rom.saveBadge.isNotBlank()) SyncBadgePill(rom.saveBadge)
                    if (rom.stateBadge.isNotBlank()) SyncBadgePill(rom.stateBadge)
                    Text(formatBytes(rom.fsSizeBytes), color = RommColors.TextMuted, style = MaterialTheme.typography.labelSmall)
                }
            }
            if (isLandscape) {
                OutlinedButton(
                    onClick = onRemove,
                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                    colors = ButtonDefaults.outlinedButtonColors(contentColor = RommColors.BadgeConflict),
                ) {
                    Icon(Icons.Default.Delete, contentDescription = null, modifier = Modifier.size(16.dp))
                    Spacer(Modifier.width(4.dp))
                    Text("Remove", style = MaterialTheme.typography.labelSmall, maxLines = 1, softWrap = false)
                }
            } else {
                IconButton(onClick = onRemove) {
                    Icon(Icons.Default.Delete, contentDescription = "Remove Local", tint = RommColors.BadgeConflict)
                }
            }
        }
    }
}
