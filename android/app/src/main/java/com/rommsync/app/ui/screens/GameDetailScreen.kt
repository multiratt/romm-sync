package com.rommsync.app.ui.screens

import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.vectorResource
import com.rommsync.app.R

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Delete
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExposedDropdownMenuBox
import androidx.compose.material3.ExposedDropdownMenuDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.MenuAnchorType
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.sp
import androidx.compose.ui.unit.dp
import com.rommsync.app.data.MissingStateErrorDTO
import com.rommsync.app.data.RomDetailDTO
import com.rommsync.app.ui.components.ConfirmDialog
import com.rommsync.app.ui.components.CoverImage
import com.rommsync.app.ui.components.PlatformBadgePill
import com.rommsync.app.ui.components.SyncBadgePill
import com.rommsync.app.ui.components.compactSummaryLine
import com.rommsync.app.ui.components.formatBytes
import com.rommsync.app.ui.components.playActionLabel
import com.rommsync.app.ui.theme.RommColors
import com.rommsync.app.viewmodel.DownloadProgressState

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun GameDetailScreen(
    detail: RomDetailDTO?,
    availableCores: List<String>,
    downloadProgress: DownloadProgressState?,
    missingStateError: MissingStateErrorDTO?,
    playButtonMode: String,
    isLandscape: Boolean,
    onBack: () -> Unit,
    onPlay: (Int) -> Unit,
    onPlaySaveOnly: (Int) -> Unit,
    onDownload: (Int, String) -> Unit,
    onCancelDownload: () -> Unit,
    onSync: (Int) -> Unit,
    onManageSaves: (Int, String) -> Unit,
    onSelectCore: (Int, String) -> Unit,
    onDeleteLocal: (Int, Boolean) -> Unit,
    onDismissMissingState: () -> Unit,
) {
    if (detail == null) {
        Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
            CircularProgressIndicator(color = RommColors.Primary)
        }
        return
    }

    var showDeleteConfirm by remember { mutableStateOf(false) }
    var coreMenuExpanded by remember { mutableStateOf(false) }

    if (showDeleteConfirm) {
        ConfirmDialog(
            title = "Remove Local ROM?",
            message = "Remove \"${detail.name}\" from this device? Server ROM, saves, and states stay untouched.",
            confirmText = "Remove",
            destructive = true,
            onConfirm = {
                showDeleteConfirm = false
                onDeleteLocal(detail.id, false)
            },
            onDismiss = { showDeleteConfirm = false },
        )
    }

    missingStateError?.let { mse ->
        AlertDialog(
            onDismissRequest = onDismissMissingState,
            containerColor = RommColors.Surface,
            title = { Text("Server State Missing (404)", color = RommColors.TextPrimary, fontWeight = FontWeight.Bold) },
            text = {
                Text(
                    "State \"${mse.label}\" (#${mse.stateId}) could not be downloaded from the server. You can continue from your battery save instead.",
                    color = RommColors.TextMuted,
                )
            },
            confirmButton = {
                Button(onClick = {
                    onDismissMissingState()
                    onPlaySaveOnly(detail.id)
                }) {
                    Text("Continue from Game Save")
                }
            },
            dismissButton = {
                TextButton(onClick = onDismissMissingState) {
                    Text("Close", color = RommColors.TextMuted)
                }
            },
        )
    }

    val activeDownload = downloadProgress?.takeIf { it.romId == detail.id }

    val infoPane: @Composable () -> Unit = {
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            CoverImage(
                localPath = detail.localCover,
                remoteUrl = detail.coverUrl,
                contentDescription = detail.name,
                modifier = Modifier
                    .fillMaxWidth()
                    .height(if (isLandscape) 220.dp else 250.dp)
                    .clip(RoundedCornerShape(14.dp)),
            )
            Text(detail.name, style = MaterialTheme.typography.headlineSmall, color = RommColors.TextPrimary, fontWeight = FontWeight.Bold)
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                itemVerticalAlignment = Alignment.CenterVertically,
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                PlatformBadgePill(detail.platformName.uppercase(), platformDir = detail.platformDir, platformSlug = detail.platformSlug, platformName = detail.platformName)
                if (detail.downloaded) SyncBadgePill("LOCAL")
                Text(formatBytes(detail.fsSizeBytes), color = RommColors.TextMuted, style = MaterialTheme.typography.bodySmall)
            }
            Card(
                modifier = Modifier.fillMaxWidth(),
                colors = CardDefaults.cardColors(containerColor = RommColors.Surface),
            ) {
                Column(modifier = Modifier.fillMaxWidth().padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            "SAVE",
                            color = RommColors.TextMuted,
                            fontSize = 11.sp,
                            fontWeight = FontWeight.Bold,
                            maxLines = 1,
                            softWrap = false,
                            modifier = Modifier.width(38.dp),
                        )
                        SyncBadgePill(detail.saveBadge)
                        if (detail.latestSaveLine.isNotBlank()) {
                            Text(
                                compactSummaryLine(detail.latestSaveLine),
                                color = RommColors.TextPrimary,
                                fontSize = 11.sp,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            "STATE",
                            color = RommColors.TextMuted,
                            fontSize = 11.sp,
                            fontWeight = FontWeight.Bold,
                            maxLines = 1,
                            softWrap = false,
                            modifier = Modifier.width(38.dp),
                        )
                        SyncBadgePill(detail.stateBadge)
                        if (detail.latestStateLine.isNotBlank()) {
                            Text(
                                compactSummaryLine(detail.latestStateLine),
                                color = RommColors.TextPrimary,
                                fontSize = 11.sp,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }
                    if (detail.saveReason.isNotBlank()) {
                        Text(detail.saveReason, color = RommColors.TextMuted, style = MaterialTheme.typography.labelSmall)
                    }
                }
            }
            if (detail.summary.isNotBlank()) {
                Text(detail.summary, color = RommColors.TextMuted, style = MaterialTheme.typography.bodySmall)
            }
        }
    }

    val actionsPane: @Composable () -> Unit = {
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            if (activeDownload != null) {
                Card(modifier = Modifier.fillMaxWidth(), colors = CardDefaults.cardColors(containerColor = RommColors.SurfaceVariant)) {
                    Column(modifier = Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Text(activeDownload.stage, color = RommColors.Primary, fontWeight = FontWeight.SemiBold)
                        if (activeDownload.fraction >= 0f) {
                            LinearProgressIndicator(progress = { activeDownload.fraction }, modifier = Modifier.fillMaxWidth())
                        } else {
                            LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
                        }
                        Text(activeDownload.detail, color = RommColors.TextMuted, style = MaterialTheme.typography.labelSmall)
                        OutlinedButton(
                            onClick = onCancelDownload,
                            colors = ButtonDefaults.outlinedButtonColors(contentColor = RommColors.BadgeConflict),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Text("Cancel Download")
                        }
                    }
                }
            } else if (detail.downloaded) {
                Button(
                    onClick = { onPlay(detail.id) },
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 10.dp),
                    modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp),
                ) {
                    Icon(Icons.Default.PlayArrow, contentDescription = null)
                    Spacer(Modifier.width(6.dp))
                    Text(playActionLabel("Play", playButtonMode), fontWeight = FontWeight.Bold, textAlign = TextAlign.Center)
                }
            } else {
                Button(
                    onClick = { onDownload(detail.id, detail.name) },
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 10.dp),
                    modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp),
                ) {
                    Icon(ImageVector.vectorResource(R.drawable.ic_cloud_download), contentDescription = null)
                    Spacer(Modifier.width(6.dp))
                    Text("Download ROM", fontWeight = FontWeight.Bold)
                }
            }

            OutlinedButton(
                onClick = { onManageSaves(detail.id, detail.name) },
                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 10.dp),
                modifier = Modifier.fillMaxWidth().heightIn(min = 46.dp),
            ) {
                Icon(ImageVector.vectorResource(R.drawable.ic_save), contentDescription = null)
                Spacer(Modifier.width(6.dp))
                Text("Manage Saves & States")
            }

            OutlinedButton(
                onClick = { onSync(detail.id) },
                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 10.dp),
                modifier = Modifier.fillMaxWidth().heightIn(min = 46.dp),
            ) {
                Icon(ImageVector.vectorResource(R.drawable.ic_sync), contentDescription = null)
                Spacer(Modifier.width(6.dp))
                Text("Sync Now")
            }

            if (availableCores.isNotEmpty()) {
                ExposedDropdownMenuBox(
                    expanded = coreMenuExpanded,
                    onExpandedChange = { coreMenuExpanded = !coreMenuExpanded },
                ) {
                    OutlinedTextField(
                        value = detail.coreOverride.ifBlank { "${detail.activeCore} (Auto)" },
                        onValueChange = {},
                        readOnly = true,
                        label = { Text("RetroArch Core") },
                        trailingIcon = { ExposedDropdownMenuDefaults.TrailingIcon(expanded = coreMenuExpanded) },
                        modifier = Modifier.menuAnchor(MenuAnchorType.PrimaryNotEditable).fillMaxWidth(),
                    )
                    ExposedDropdownMenu(
                        expanded = coreMenuExpanded,
                        onDismissRequest = { coreMenuExpanded = false },
                    ) {
                        DropdownMenuItem(
                            text = { Text("Auto (${detail.activeCore})") },
                            onClick = {
                                coreMenuExpanded = false
                                onSelectCore(detail.id, "")
                            },
                        )
                        availableCores.forEach { core ->
                            DropdownMenuItem(
                                text = { Text(core) },
                                onClick = {
                                    coreMenuExpanded = false
                                    onSelectCore(detail.id, core)
                                },
                            )
                        }
                    }
                }
                Text(
                    text = "Requires ${detail.coreOverride.ifBlank { detail.activeCore }}_libretro_android.so in RetroArch > Online Updater > Core Downloader",
                    color = RommColors.TextMuted,
                    style = MaterialTheme.typography.labelSmall,
                )
            }

            if (detail.downloaded) {
                OutlinedButton(
                    onClick = { showDeleteConfirm = true },
                    colors = ButtonDefaults.outlinedButtonColors(contentColor = RommColors.BadgeConflict),
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 10.dp),
                    modifier = Modifier.fillMaxWidth().heightIn(min = 44.dp),
                ) {
                    Icon(Icons.Default.Delete, contentDescription = null)
                    Spacer(Modifier.width(6.dp))
                    Text("Remove Local ROM")
                }
            }
        }
    }

    Column(modifier = Modifier.fillMaxSize()) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            IconButton(onClick = onBack) {
                Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "Back", tint = RommColors.TextPrimary)
            }
            Text("Game Details", style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold, color = RommColors.TextPrimary)
        }
        if (isLandscape) {
            Row(
                modifier = Modifier.fillMaxSize().padding(horizontal = 16.dp, vertical = 8.dp),
                horizontalArrangement = Arrangement.spacedBy(16.dp),
            ) {
                Column(modifier = Modifier.weight(0.60f).fillMaxHeight().verticalScroll(rememberScrollState())) {
                    infoPane()
                }
                Column(modifier = Modifier.weight(0.40f).fillMaxHeight().verticalScroll(rememberScrollState())) {
                    actionsPane()
                }
            }
        } else {
            Column(
                modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = 14.dp, vertical = 8.dp),
                verticalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                infoPane()
                actionsPane()
            }
        }
    }
}
