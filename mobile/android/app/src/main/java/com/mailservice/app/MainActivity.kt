package com.mailservice.app

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import com.mailservice.app.notify.NewMail
import com.mailservice.app.ui.App
import com.mailservice.app.ui.theme.MailTheme

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        setContent {
            MailTheme {
                App()
            }
        }
    }

    // On screen the list shows new mail itself; notifications are for when it isn't
    override fun onStart() {
        super.onStart()
        NewMail.foreground = true
    }

    override fun onStop() {
        NewMail.foreground = false
        super.onStop()
    }
}
