package kz.yerek.aireply

import android.content.Context
import android.content.Intent
import android.graphics.Color
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.SideEffect
import androidx.core.view.WindowCompat
import androidx.lifecycle.lifecycleScope
import kotlinx.coroutines.launch
import kz.yerek.aireply.core.lang.AppLanguage
import kz.yerek.aireply.core.lang.LocalizedContext
import kz.yerek.aireply.push.AppLink
import kz.yerek.aireply.push.PushPayload
import kz.yerek.aireply.push.AppLinks
import kz.yerek.aireply.ui.navigation.Routes
import kz.yerek.aireply.ui.LocalServices
import kz.yerek.aireply.ui.common.AppWindow
import kz.yerek.aireply.ui.design.AIReplyTheme
import kz.yerek.aireply.ui.navigation.AppNavHost

/**
 * The only Activity.
 *
 * WHAT OPENS IT. The launcher, and a tapped notification, whether the system
 * showed it (the app was in the background: Firebase starts the launcher
 * activity with the push data as String extras) or the app did (in the
 * foreground: the same extras). It is singleTask, so a tap while it exists
 * arrives in [onNewIntent] and is handled exactly like a cold start. The
 * destination goes to PendingNavigation, which holds it until every gate
 * (consent, sign-in, onboarding) is behind.
 *
 * LANGUAGE. The interface language is applied in [attachBaseContext] by wrapping
 * the base Context, which is the mechanism that works identically on every API
 * level this app supports and, crucially, is the same mechanism the keyboard
 * uses. One approach, two components, no divergence. When the user changes the
 * language the Activity is recreated, because a Context's locale is fixed once
 * its resources are resolved.
 */
class MainActivity : ComponentActivity() {

    private var attachedLanguage: AppLanguage? = null

    override fun attachBaseContext(newBase: Context) {
        val language = AIReplyApplication.services(newBase).settings.appLanguage
        attachedLanguage = language
        super.attachBaseContext(LocalizedContext.wrap(newBase, language))
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // auto() would still choose a dark navigation scrim on API 26–28
        // from Android's night mode. These bars belong to our light UI.
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.light(Color.TRANSPARENT, Color.BLACK),
            navigationBarStyle = SystemBarStyle.light(getColor(R.color.window_background), Color.BLACK)
        )
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            window.decorView.isForceDarkAllowed = false
        }

        val services = AIReplyApplication.services(this)
        // The keyboard may have run since this screen was last open, and it
        // reads the same file. Re-reading here keeps the two in step.
        services.configuration.reload()

        observeLanguageChanges()

        // Channels in the current language, the push token, the installation.
        services.push.onAppLaunched()

        // A re-created Activity (restored state) must not replay the intent
        // that opened it the first time; a new one arrives in onNewIntent.
        if (savedInstanceState == null) handleExternalIntent(intent)
        else if (services.notificationOpens.pending.value == null && savedInstanceState.containsKey(STATE_TAP_AT)) {
            services.notificationOpens.enqueue(
                savedInstanceState.getString(STATE_TAP_ID),
                savedInstanceState.getString(STATE_TAP_OWNER),
                savedInstanceState.getLong(STATE_TAP_AT)
            )
        }

        val debugScreen = if (BuildConfig.DEBUG) intent?.getStringExtra(EXTRA_DEBUG_SCREEN) else null

        setContent {
            SideEffect {
                WindowCompat.getInsetsController(window, window.decorView).apply {
                    isAppearanceLightStatusBars = true
                    isAppearanceLightNavigationBars = true
                }
            }

            CompositionLocalProvider(LocalServices provides services) {
                AIReplyTheme {
                    AppWindow(this@MainActivity) {
                        AppNavHost(debugScreen = debugScreen)
                    }
                }
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        handleExternalIntent(intent)
    }

    override fun onResume() {
        super.onResume()
        val services = AIReplyApplication.services(this)
        services.configuration.reload()
        // The balance may have changed while the app was away, a website payment for one. A tapped
        // notification also arrives just before this, so it opens on current numbers. Start-up reads
        // the account by itself.
        val account = services.account.state.value
        if (account.bootstrapComplete && account.isSignedIn) lifecycleScope.launch { services.account.refresh() }
        // A profile change that could not reach the server is retried on every return.
        lifecycleScope.launch { services.profileSync.pushPending() }
        // A feature switched on meanwhile (purchases, the support chat) shows without a restart.
        lifecycleScope.launch { services.account.reloadConfigIfStale() }
        // The notification permission may have changed in system settings.
        services.push.onResume()
        services.inbox.onForeground()
        // A purchase paid meanwhile, or never handed over, goes to the server.
        services.resumePurchases()
        // An operator may have answered meanwhile: the chat's badge.
        if (services.account.state.value.features?.supportChat == true) services.support.refreshUnread()
        // The keyboard may have been switched on or off in system settings.
        services.diagnostics.onResume()
    }

    override fun onStop() {
        super.onStop()
        // The only Activity: stopping it is the app going to the background.
        val services = AIReplyApplication.services(this)
        services.productEvents.flush()
        services.push.onBackground()
    }

    /**
     * A tapped notification. Its extras are removed once handled, so a
     * re-creation of this Activity cannot open them again.
     */
    private fun handleExternalIntent(intent: Intent?) {
        if (intent == null) return
        // Reopened from Recents: the extras are the ones already handled.
        if (intent.flags and Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY != 0) return
        val services = AIReplyApplication.services(this)
        val extras = intent.extras
        val isSystemTap = extras?.containsKey(PushPayload.KEY_NOTIFICATION_ID) == true ||
            extras?.containsKey("google.message_id") == true || extras?.containsKey("gcm.message_id") == true
        if (isSystemTap) {
            val data = PushPayload.KEYS.associateWith { key -> extras?.getString(key) }
            PushPayload.KEYS.forEach(intent::removeExtra)
            intent.removeExtra("google.message_id")
            intent.removeExtra("gcm.message_id")
            // The callback queues the ID. Only the authenticated detail endpoint
            // decides its destination, after the graph is ready.
            if (services.push.onNotificationOpened(data) == null && PushPayload.from(data) == null) {
                services.notificationOpens.enqueue(null, services.account.state.value.user?.id ?: services.pushState.accountUserId)
            }
            return
        }
        if (intent.action == Intent.ACTION_VIEW) {
            val raw = intent.dataString
            intent.data = null
            when (val link = AppLinks.parse(raw)) {
                is AppLink.Screen -> services.navigation.open(link.screen)
                is AppLink.Web -> {
                    // Explicit VIEW intents can bypass the manifest's scheme
                    // filter. Giveaway access needs a verified inbox ID.
                    if (link.url.substringBefore('?').endsWith("/giveaway")) services.navigation.open(Routes.Inbox)
                    else services.navigation.openWeb(link.url)
                }
                AppLink.None -> services.navigation.open(Routes.Inbox)
            }
        }
    }

    override fun onSaveInstanceState(outState: Bundle) {
        AIReplyApplication.services(this).notificationOpens.pending.value?.takeUnless { it.fromHistory }?.let { pending ->
            outState.putString(STATE_TAP_ID, pending.notificationId)
            outState.putString(STATE_TAP_OWNER, pending.owner)
            outState.putLong(STATE_TAP_AT, pending.at)
        }
        super.onSaveInstanceState(outState)
    }

    /**
     * A language change cannot be applied to a Context that already resolved its
     * resources, so the screen is rebuilt. Done here rather than in the settings
     * screen so every route gets it, including one reached by a deep link.
     */
    private fun observeLanguageChanges() {
        val settings = AIReplyApplication.services(this).settings
        lifecycleScope.launch {
            settings.changes().collect {
                if (settings.appLanguage != attachedLanguage) recreate()
            }
        }
    }

    companion object {
        private const val STATE_TAP_ID = "notification.pending.id"
        private const val STATE_TAP_OWNER = "notification.pending.owner"
        private const val STATE_TAP_AT = "notification.pending.at"
        /**
         * DEBUG builds only, for reviewing a screen on an emulator without an
         * account: `onboarding` (the first run), or a route such as `compose`,
         * `permissions`, `paste_help`:
         * `adb shell am start -n kz.yerek.aireply/.MainActivity --es kz.yerek.aireply.debugScreen onboarding`.
         */
        const val EXTRA_DEBUG_SCREEN = "kz.yerek.aireply.debugScreen"
        const val DEBUG_SCREEN_ONBOARDING = "onboarding"
    }
}
