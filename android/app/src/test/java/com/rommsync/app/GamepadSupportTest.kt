package com.rommsync.app

import android.view.KeyEvent
import android.view.MotionEvent
import com.rommsync.app.platform.AndroidInputProfile
import com.rommsync.app.platform.ConnectedController
import com.rommsync.app.platform.GamepadSupport
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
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
                dpadMode = "analog_left",
                overrideInGame = true,
                navMap = mapOf("confirm" to KeyEvent.KEYCODE_BUTTON_A, "back" to GamepadSupport.CLEARED_KEYCODE),
                navSources = mapOf("confirm" to "KeyEvent"),
            ),
        )
        val raw = GamepadSupport.serializeProfiles(orig)
        val parsed = GamepadSupport.deserializeProfiles(raw)
        assertEquals(orig, parsed)
    }

    @Test
    fun motionAxisMapsTriggersAndHatToKeyCodes() {
        assertEquals(KeyEvent.KEYCODE_BUTTON_L2, GamepadSupport.axisValueToKeyCode(MotionEvent.AXIS_LTRIGGER, 0.9f))
        assertEquals(KeyEvent.KEYCODE_BUTTON_R2, GamepadSupport.axisValueToKeyCode(MotionEvent.AXIS_RTRIGGER, 0.9f))
        assertEquals(KeyEvent.KEYCODE_DPAD_LEFT, GamepadSupport.axisValueToKeyCode(MotionEvent.AXIS_HAT_X, -1.0f))
        assertEquals(KeyEvent.KEYCODE_DPAD_DOWN, GamepadSupport.axisValueToKeyCode(MotionEvent.AXIS_HAT_Y, 1.0f))
        assertNull(GamepadSupport.axisValueToKeyCode(MotionEvent.AXIS_LTRIGGER, 0.1f))
    }

    @Test
    fun universalTriggerAndDpadModesWorkForDigitalAnalogAndDefault() {
        // Digital-only controller (e.g. Switch Pro sending KeyEvent 104/105)
        val digital = AndroidInputProfile(
            overrideInGame = true,
            dpadMode = "keys",
            navMap = mapOf("l2" to KeyEvent.KEYCODE_BUTTON_L2, "r2" to KeyEvent.KEYCODE_BUTTON_R2),
            navSources = mapOf("l2" to "KeyEvent", "r2" to "KeyEvent"),
        )
        val outDig = GamepadSupport.buildRetroArchAndroidInputLines(digital, "xbox")
        assertTrue(outDig.contains("input_player1_l2_btn = \"104\""))
        assertTrue(outDig.contains("input_player1_l2_axis = \"nul\""))
        assertTrue(outDig.contains("input_player1_r2_btn = \"105\""))
        assertTrue(outDig.contains("input_player1_up_btn = \"19\""))

        // Analog triggers (e.g. Xbox LTRIGGER / GAS)
        val analog = AndroidInputProfile(
            overrideInGame = true,
            dpadMode = "analog_left",
            navMap = mapOf("l2" to KeyEvent.KEYCODE_BUTTON_L2, "r2" to KeyEvent.KEYCODE_BUTTON_R2),
            navSources = mapOf("l2" to "Motion/LTRIGGER(0.85)", "r2" to "Motion/GAS(0.90)"),
        )
        val outAna = GamepadSupport.buildRetroArchAndroidInputLines(analog, "xbox")
        assertTrue(outAna.contains("input_player1_l2_axis = \"+6\""))
        assertTrue(outAna.contains("input_player1_l2_btn = \"nul\""))
        assertTrue(outAna.contains("input_player1_r2_axis = \"+9\""))
        assertTrue(outAna.contains("input_player1_analog_dpad_mode = \"1\""))

        // Unknown/default source -> dual-mode (both _btn and _axis active simultaneously)
        val dual = AndroidInputProfile(overrideInGame = true)
        val outDual = GamepadSupport.buildRetroArchAndroidInputLines(dual, "xbox")
        assertTrue(outDual.contains("input_player1_l2_btn = \"104\""))
        assertTrue(outDual.contains("input_player1_l2_axis = \"+6\""))
        assertTrue(outDual.contains("input_player1_r2_btn = \"105\""))
        assertTrue(outDual.contains("input_player1_r2_axis = \"+7\""))
        assertTrue(outDual.contains("input_player1_up_btn = \"h0up\""))
    }

    @Test
    fun diagnosticSummaryIncludesProfilesWithoutSecrets() {
        val pads = listOf(ConnectedController(15, "Nintendo Switch Pro Controller", vendorId = 0x057e, productId = 0x2009, isExternal = true))
        val profs = mapOf("Nintendo Switch Pro Controller" to AndroidInputProfile(overrideInGame = true, navMap = mapOf("l2" to 104), navSources = mapOf("l2" to "KeyEvent")))
        val diag = GamepadSupport.buildInputProfilesDiagnostic(pads, profs, "Nintendo Switch Pro Controller", "", "auto")
        assertTrue(diag.contains("vidpid=057e:2009"))
        assertTrue(diag.contains("l2=btn:104"))
        assertFalse(diag.lowercase().contains("token"))
        assertFalse(diag.lowercase().contains("password"))
    }

    @Test
    fun sourceDrivenDpadBindingsAutoDetectHatVsKeyEvent() {
        val hatBound = AndroidInputProfile(
            overrideInGame = true,
            navMap = mapOf(
                "up" to KeyEvent.KEYCODE_DPAD_UP,
                "down" to KeyEvent.KEYCODE_DPAD_DOWN,
                "left" to KeyEvent.KEYCODE_DPAD_LEFT,
                "right" to KeyEvent.KEYCODE_DPAD_RIGHT,
            ),
            navSources = mapOf(
                "up" to "Motion/HAT_Y(-1.00)",
                "down" to "Motion/HAT_Y(1.00)",
                "left" to "Motion/HAT_X(-1.00)",
                "right" to "Motion/HAT_X(1.00)",
            ),
        )
        val outHat = GamepadSupport.buildRetroArchAndroidInputLines(hatBound, "xbox")
        assertTrue(outHat.contains("input_player1_up_btn = \"h0up\""))
        assertTrue(outHat.contains("input_player1_down_btn = \"h0down\""))

        val keyBound = AndroidInputProfile(
            overrideInGame = true,
            navMap = mapOf("up" to KeyEvent.KEYCODE_DPAD_UP, "down" to KeyEvent.KEYCODE_DPAD_DOWN),
            navSources = mapOf("up" to "KeyEvent", "down" to "KeyEvent"),
        )
        val outKey = GamepadSupport.buildRetroArchAndroidInputLines(keyBound, "xbox")
        assertTrue(outKey.contains("input_player1_up_btn = \"19\""))
        assertTrue(outKey.contains("input_player1_down_btn = \"20\""))
    }
}
