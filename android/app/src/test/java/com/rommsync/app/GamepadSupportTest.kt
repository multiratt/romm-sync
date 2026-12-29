package com.rommsync.app

import android.view.KeyEvent
import com.rommsync.app.platform.AndroidInputProfile
import com.rommsync.app.platform.ConnectedController
import com.rommsync.app.platform.GamepadSupport
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class GamepadSupportTest {
    @Test
    fun effectiveProfileKeyPrioritizesExternalControllerAndLock() {
        val pads = listOf(
            ConnectedController(1, "Built-in Pad", isExternal = false),
            ConnectedController(2, "Xbox Series Controller", vendorId = 0x045e, productId = 0x0b12, isExternal = true),
        )
        val profiles = mapOf(
            "Built-in Pad" to AndroidInputProfile(buttonLayout = "nintendo"),
            "Xbox Series Controller" to AndroidInputProfile(buttonLayout = "xbox"),
        )
        assertEquals("Xbox Series Controller", GamepadSupport.effectiveProfileKey("", profiles, pads))
        assertEquals("Built-in Pad", GamepadSupport.effectiveProfileKey("Built-in Pad", profiles, pads))
    }

    @Test
    fun clearFirstDuplicateConflictDetection() {
        val base = AndroidInputProfile(buttonLayout = "xbox")
        assertEquals("back", GamepadSupport.findNavConflict(base, "confirm", KeyEvent.KEYCODE_BUTTON_B, "xbox"))

        val cleared = base.copy(navMap = mapOf("back" to GamepadSupport.CLEARED_KEYCODE))
        assertNull(GamepadSupport.findNavConflict(cleared, "confirm", KeyEvent.KEYCODE_BUTTON_B, "xbox"))

        val rebound = cleared.copy(navMap = cleared.navMap + ("confirm" to KeyEvent.KEYCODE_BUTTON_B))
        assertEquals("confirm", GamepadSupport.actionForKeyCode(KeyEvent.KEYCODE_BUTTON_B, rebound, "xbox"))
    }

    @Test
    fun serializeAndDeserializeProfilesRoundTrip() {
        val orig = mapOf(
            "Xbox Series Controller" to AndroidInputProfile(
                buttonLayout = "xbox",
                overrideInGame = true,
                navMap = mapOf("confirm" to KeyEvent.KEYCODE_BUTTON_A, "back" to GamepadSupport.CLEARED_KEYCODE),
            ),
        )
        val raw = GamepadSupport.serializeProfiles(orig)
        val parsed = GamepadSupport.deserializeProfiles(raw)
        assertEquals(orig, parsed)
    }

    @Test
    fun vidPidHexFormatsLowercaseFourDigitHex() {
        val pad = ConnectedController(1, "Xbox Series Controller", vendorId = 0x045e, productId = 0x0b12, isExternal = true)
        assertEquals("045e:0b12", pad.vidPidHex)
        assertTrue(GamepadSupport.keyCodeLabel(KeyEvent.KEYCODE_BUTTON_L2).contains("L2"))
    }
}
