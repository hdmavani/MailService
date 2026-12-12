package com.mailservice.app.ui

import com.mailservice.app.util.ComposeDraft
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Test

class ComposeStateTest {
    private val signatures = mapOf("a@example.com" to "Ann\nExample Co", "b@example.com" to "Bea")

    @Test
    fun newMessageStartsSignedAndUnchanged() {
        val state = ComposeState(ComposeDraft(), "a@example.com") { signatures[it] }
        assertEquals("\n\n-- \nAnn\nExample Co", state.body)
        assertFalse(state.changed)
    }

    @Test
    fun changingFromSwapsTheSignature() {
        val state = ComposeState(ComposeDraft(), "a@example.com") { signatures[it] }
        state.body = "Hello" + state.body
        state.pickFrom("b@example.com")
        assertEquals("Hello\n\n-- \nBea", state.body)
        state.pickFrom("c@example.com") // no signature
        assertEquals("Hello", state.body)
        state.pickFrom("a@example.com")
        assertEquals("Hello\n\n-- \nAnn\nExample Co", state.body)
    }

    @Test
    fun anEditedSignatureIsLeftAlone() {
        val state = ComposeState(ComposeDraft(), "a@example.com") { signatures[it] }
        state.body = state.body.replace("Example Co", "Example Ltd")
        state.pickFrom("b@example.com")
        assertEquals("\n\n-- \nAnn\nExample Ltd", state.body)
        assertEquals("b@example.com", state.from)
    }

    @Test
    fun savedDraftsKeepTheirOwnText() {
        val state = ComposeState(ComposeDraft(body = "Draft text", replacesDraftId = "d1"), "a@example.com") { signatures[it] }
        assertEquals("Draft text", state.body)
        state.pickFrom("b@example.com")
        assertEquals("Draft text", state.body)
    }
}
