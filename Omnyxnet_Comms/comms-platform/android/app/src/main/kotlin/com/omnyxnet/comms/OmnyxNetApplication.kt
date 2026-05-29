// OmnyxNetApplication.kt — Application entry point
// Requirement: Android Frontend
package com.omnyxnet.comms

import android.app.Application
import android.util.Log
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch

class OmnyxNetApplication : Application() {
    val applicationScope = CoroutineScope(SupervisorJob() + Dispatchers.Main)

    override fun onCreate() {
        super.onCreate()
        Log.i(TAG, "OmnyxNet Application starting")
        applicationScope.launch(Dispatchers.IO) {
            BackendIPCClient.getInstance().connect()
        }
    }

    companion object {
        private const val TAG = "OmnyxNetApp"
    }
}
