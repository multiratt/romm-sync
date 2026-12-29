package com.rommsync.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import com.rommsync.app.data.ExternalLaunchSpec
import com.rommsync.app.data.RomDetailDTO
import com.rommsync.app.data.RommCoreRepository
import com.rommsync.app.data.SaveEntryDTO
import com.rommsync.app.ui.components.playActionLabel
import com.rommsync.app.ui.components.playModeShortLabel

class CoreModelsTest {
    @Test
    fun deserializeRomDetail() {
        val raw = """
            {
              "id": 99,
              "platform_id": 2,
              "platform_slug": "gba",
              "platform_dir": "gba",
              "platform_name": "Game Boy Advance",
              "name": "Metroid Fusion",
              "downloaded": true,
              "save_badge": "SYNC",
              "state_badge": "SERVER",
              "latest_save_line": "autosave · 2026-12-27 21:00 · Handheld A"
            }
        """.trimIndent()
        val dto = RommCoreRepository.json.decodeFromString<RomDetailDTO>(raw)
        assertEquals(99, dto.id)
        assertEquals("Metroid Fusion", dto.name)
        assertTrue(dto.downloaded)
        assertEquals("SYNC", dto.saveBadge)
        assertEquals("SERVER", dto.stateBadge)
    }

    @Test
    fun deserializeExternalLaunchSpec() {
        val raw = """
            {
              "session_id": "abc123",
              "rom_id": 7,
              "rom_name": "Golden Sun",
              "core_name": "mgba",
              "core_libretro_file": "mgba_libretro_android.so",
              "rom_path": "/storage/emulated/0/RomM-Sync/roms/gba/Golden Sun.gba"
            }
        """.trimIndent()
        val spec = RommCoreRepository.json.decodeFromString<ExternalLaunchSpec>(raw)
        assertEquals("abc123", spec.sessionId)
        assertEquals("mgba_libretro_android.so", spec.coreLibretroFile)
    }

    @Test
    fun deserializeSaveEntry() {
        val raw = """
            {
              "slot_name": "autosave",
              "display_name": "autosave",
              "badge": "LOCAL",
              "is_active": true,
              "has_local": true,
              "has_server": false,
              "effective_time_ms": 1735300000000
            }
        """.trimIndent()
        val entry = RommCoreRepository.json.decodeFromString<SaveEntryDTO>(raw)
        assertTrue(entry.isActive)
        assertTrue(entry.hasLocal)
        assertEquals("LOCAL", entry.badge)
    }

    @Test
    fun playModeLabelsMatchRocknix() {
        assertEquals("Sync Save", playModeShortLabel("save"))
        assertEquals("Sync Save", playModeShortLabel(""))
        assertEquals("Sync Save", playModeShortLabel("unknown"))
        assertEquals("Latest State", playModeShortLabel("latest_state_all"))
        assertEquals("Local State", playModeShortLabel("latest_state_local"))

        assertEquals("Continue Playing (Sync Save)", playActionLabel("Continue Playing", "save"))
        assertEquals("Continue Playing (Latest State)", playActionLabel("Continue Playing", "latest_state_all"))
        assertEquals("Download & Play (Local State)", playActionLabel("Download & Play", "latest_state_local"))
        assertEquals("Play (Latest State)", playActionLabel("Play", "latest_state_all"))
    }
}
