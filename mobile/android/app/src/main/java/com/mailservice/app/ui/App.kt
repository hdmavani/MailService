package com.mailservice.app.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.lifecycle.viewmodel.compose.viewModel

@Composable
fun App(vm: AppViewModel = viewModel()) {
    if (vm.restoring) {
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
        return
    }
    if (!vm.signedIn) {
        SignInScreen(vm)
        return
    }

    BackHandler(enabled = vm.stack.size > 1) {
        val top = vm.stack.last()
        // Compose asks before throwing away what was written (ComposeScreen)
        if (top !is Screen.Compose) vm.back()
    }

    when (vm.stack.last()) {
        Screen.Mailbox -> MailboxScreen(vm)
        is Screen.Reader -> vm.reader?.let { ReaderScreen(vm, it) }
        is Screen.Compose -> vm.compose?.let { ComposeScreen(vm, it) }
    }
}
