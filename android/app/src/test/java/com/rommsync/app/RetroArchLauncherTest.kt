package com.rommsync.app

import org.junit.Assert.assertEquals
import org.junit.Test
import com.rommsync.app.platform.GamepadSupport
import com.rommsync.app.platform.RetroArchLauncher

class RetroArchLauncherTest {
    @Test
    fun coreLibraryPathFormatsAndroidPackage() {
        val path = RetroArchLauncher.coreLibraryPath("com.retroarch.aarch64", "mgba_libretro_android.so")
        assertEquals("/data/user/0/com.retroarch.aarch64/cores/mgba_libretro_android.so", path)
        val custom = RetroArchLauncher.coreLibraryPath(
            "com.retroarch.aarch64",
            "gambatte_libretro_android.so",
            "/data/user/10/com.retroarch.aarch64/",
        )
        assertEquals("/data/user/10/com.retroarch.aarch64/cores/gambatte_libretro_android.so", custom)
    }

    @Test
    fun externalDirAndDefaultConfigUseRetroArchPackage() {
        assertEquals(
            "/storage/emulated/0/Android/data/com.retroarch.aarch64/files",
            RetroArchLauncher.externalDirFor("/storage/emulated/0/", "com.retroarch.aarch64"),
        )
        assertEquals(
            "/storage/emulated/0/Android/data/com.retroarch.aarch64/files/retroarch.cfg",
            RetroArchLauncher.defaultConfigPath("/storage/emulated/0", "com.retroarch.aarch64"),
        )
    }

    @Test
    fun gamepadClampDoesNotWrapAround() {
        assertEquals(0, GamepadSupport.clampIndex(0, -1, 5))
        assertEquals(4, GamepadSupport.clampIndex(4, 1, 5))
        assertEquals(2, GamepadSupport.clampIndex(1, 1, 5))
        assertEquals(0, GamepadSupport.clampIndex(0, 1, 0))
    }
}
