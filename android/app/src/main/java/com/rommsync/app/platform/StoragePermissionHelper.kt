package com.rommsync.app.platform

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.Settings
import java.io.File

object StoragePermissionHelper {
    const val DEFAULT_ROOT_DIR_NAME = "RomM-Sync"

    fun hasAllFilesAccess(): Boolean {
        return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            Environment.isExternalStorageManager()
        } else {
            true
        }
    }

    fun createAllFilesAccessIntent(context: Context): Intent {
        return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            Intent(Settings.ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION).apply {
                data = Uri.parse("package:${context.packageName}")
            }
        } else {
            Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS).apply {
                data = Uri.parse("package:${context.packageName}")
            }
        }
    }

    fun defaultStorageRoot(): File {
        val ext = Environment.getExternalStorageDirectory()
        return File(ext, DEFAULT_ROOT_DIR_NAME)
    }

    fun ensureDirectories(root: File = defaultStorageRoot()) {
        listOf("roms", "savestates", "bios", "cache").forEach { sub ->
            File(root, sub).mkdirs()
        }
    }
}
