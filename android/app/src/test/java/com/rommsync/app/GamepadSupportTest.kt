package com.rommsync.app

import android.view.KeyEvent
import android.view.MotionEvent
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
    fun motionAxisMapsTriggersAndHatToKeyCodes() {
        assertEquals(KeyEvent.KEYCODE_BUTTON_L2, GamepadSupport.axisValueToKeyCode(MotionEvent.AXIS_LTRIGGER, 0.9f))
        assertEquals(KeyEvent.KEYCODE_BUTTON_R2, GamepadSupport.axisValueToKeyCode(MotionEvent.AXIS_RTRIGGER, 0.9f))
        assertEquals(KeyEvent.KEYCODE_DPAD_LEFT, GamepadSupport.axisValueToKeyCode(MotionEvent.AXIS_HAT_X, -1.0f))
        assertEquals(KeyEvent.KEYCODE_DPAD_DOWN, GamepadSupport.axisValueToKeyCode(MotionEvent.AXIS_HAT_Y, 1.0f))
        assertNull(GamepadSupport.axisValueToKeyCode(MotionEvent.AXIS_LTRIGGER, 0.1f))
    }

    @Test
    fun buildRetroArchAndroidInputLinesRespectsOverrideAndCleared() {
        val off = AndroidInputProfile(buttonLayout = "xbox", overrideInGame = false)
        assertEquals("", GamepadSupport.buildRetroArchAndroidInputLines(off, "xbox"))

        val on = AndroidInputProfile(
            buttonLayout = "xbox",
            overrideInGame = true,
            navMap = mapOf(
                "confirm" to KeyEvent.KEYCODE_BUTTON_A,
                "back" to GamepadSupport.CLEARED_KEYCODE,
                "l2" to KeyEvent.KEYCODE_BUTTON_L2,
                "r2" to KeyEvent.KEYCODE_BUTTON_R2,
                "guide" to KeyEvent.KEYCODE_BUTTON_MODE,
            ),
            navSources = mapOf(
                "l2" to "Motion/LTRIGGER(0.85)",
                "r2" to "Motion/GAS(0.90)",
            ),
        )
        val out = GamepadSupport.buildRetroArchAndroidInputLines(on, "xbox")
        assertTrue(out.contains("input_autodetect_enable = \"false\""))
        // RetroPad positional alignment: confirm(South)->b, back(East)->a
        assertTrue(out.contains("input_player1_b_btn = \"${KeyEvent.KEYCODE_BUTTON_A}\""))
        assertTrue(out.contains("input_player1_a_btn = \"nul\""))
        assertTrue(out.contains("input_player1_l2_axis = \"+6\""))
        assertTrue(out.contains("input_player1_r2_axis = \"+9\""))
        assertTrue(out.contains("input_menu_toggle_btn = \"${KeyEvent.KEYCODE_BUTTON_MODE}\""))
        assertTrue(out.contains("input_player1_up_btn = \"h0up\""))
        assertTrue(out.contains("input_player1_l_x_plus_axis = \"+0\""))
        assertTrue(out.contains("input_player1_r_y_minus_axis = \"-3\""))
    }

    @Test
    fun vidPidHexAndDescribeController() {
        val pad = ConnectedController(5, "Xbox Series Controller", vendorId = 0x045e, productId = 0x0b12, isExternal = true)
        assertEquals("045e:0b12", pad.vidPidHex)
        assertTrue(GamepadSupport.describeController(pad).contains("vidpid=045e:0b12"))
    }
}
