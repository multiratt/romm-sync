package com.rommsync.app.ui.screens

import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.vectorResource
import com.rommsync.app.R

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.rommsync.app.platform.RetroArchInstall
import com.rommsync.app.platform.StoragePermissionHelper
import com.rommsync.app.ui.components.SyncBadgePill
import com.rommsync.app.ui.theme.RommColors

@Composable
fun PermissionScreen(
    installedRetroArch: List<RetroArchInstall>,
    onContinueWithoutPermission: () -> Unit,
) {
    val context = LocalContext.current
    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(RommColors.Background)
            .verticalScroll(rememberScrollState())
            .padding(24.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        Card(
            colors = CardDefaults.cardColors(containerColor = RommColors.Surface),
            modifier = Modifier.widthIn(max = 520.dp).fillMaxWidth(),
        ) {
            Column(
                modifier = Modifier.padding(24.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Icon(ImageVector.vectorResource(R.drawable.ic_folder_open), contentDescription = null, tint = RommColors.Primary, modifier = Modifier.size(40.dp))
                Text(
                    "Storage Access Required",
                    style = MaterialTheme.typography.headlineSmall,
                    color = RommColors.TextPrimary,
                    fontWeight = FontWeight.Bold,
                )
                Text(
                    "RomM-Sync stores ROMs, saves, save states, and BIOS files in /sdcard/RomM-Sync so RetroArch can read and write them directly.",
                    color = RommColors.TextMuted,
                )
                if (installedRetroArch.isNotEmpty()) {
                    SyncBadgePill("RetroArch Ready: ${installedRetroArch.first().label}")
                } else {
                    SyncBadgePill("RetroArch Not Detected")
                }
                Spacer(Modifier.height(6.dp))
                Button(
                    onClick = { context.startActivity(StoragePermissionHelper.createAllFilesAccessIntent(context)) },
                    modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp),
                ) {
                    Text("Grant All Files Access")
                }
                androidx.compose.material3.TextButton(
                    onClick = onContinueWithoutPermission,
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Text("Check Again", color = RommColors.TextMuted)
                }
            }
        }
    }
}
