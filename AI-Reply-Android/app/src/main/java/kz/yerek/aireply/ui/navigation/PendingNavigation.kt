package kz.yerek.aireply.ui.navigation

import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kz.yerek.aireply.push.AppScreen
import kz.yerek.aireply.push.AppLink
import kz.yerek.aireply.push.AppLinks

/**
 * A screen asked for from outside the navigation graph — a tapped
 * notification — kept until the app can show it.
 *
 * Сыртқы сілтеме күте тұрады: кіру, келісім не онбординг аяқталғанша.
 *
 * The request survives the gates: while sign-in, the legal consent, the
 * registration step or onboarding is on screen, it stays pending and is applied
 * the moment Home is reachable, never around a gate. A newer request replaces
 * an older one; applying it consumes it, so it cannot fire twice. One that
 * waited longer than [LIFETIME_MS] is dropped: signing in much later must not
 * jump to a screen the user has forgotten asking for.
 */
class PendingNavigation(private val clock: () -> Long = System::currentTimeMillis) {

    private val _route = MutableStateFlow<String?>(null)
    val route: StateFlow<String?> = _route.asStateFlow()

    /** A browser destination waits behind the exact same sign-in and consent gates. */
    data class WebRequest(val id: Long, val url: String, val owner: String?, val requestedAt: Long)
    private val _pendingWeb = MutableStateFlow<WebRequest?>(null)
    val pendingWeb: StateFlow<WebRequest?> = _pendingWeb.asStateFlow()
    private var currentOwner: String? = null
    private var routeOwner: String? = null
    private var nextRequestId = 0L

    @Volatile
    private var openedAt = 0L

    @Synchronized
    fun open(route: String) {
        openedAt = clock()
        routeOwner = currentOwner
        _pendingWeb.value = null
        _route.value = route
    }

    fun open(screen: AppScreen) = open(routeFor(screen))

    @Synchronized
    fun openWeb(url: String, accountId: String? = currentOwner) {
        val web = AppLinks.parse(url) as? AppLink.Web ?: return
        if (accountId != null && currentOwner != null && accountId != currentOwner) return
        _route.value = null
        _pendingWeb.value = WebRequest(++nextRequestId, web.url, accountId, clock())
    }

    /** Consume before launching the browser, so rotation and returning cannot launch it again. */
    @Synchronized
    fun consumeWeb(request: WebRequest): Boolean {
        if (_pendingWeb.value?.id != request.id) return false
        _pendingWeb.value = null
        return (request.owner == null || request.owner == currentOwner) &&
            clock() - request.requestedAt in 0..LIFETIME_MS
    }

    /** A request queued before sign-in binds once; changing an established owner drops it. */
    @Synchronized
    fun accountChanged(userId: String?) {
        if (currentOwner != null && currentOwner != userId) clear()
        currentOwner = userId
        if (userId != null) {
            if (_route.value != null && routeOwner == null) routeOwner = userId
            _pendingWeb.value?.takeIf { it.owner == null }?.let { _pendingWeb.value = it.copy(owner = userId) }
        }
    }

    @Synchronized
    fun clear() {
        _route.value = null
        _pendingWeb.value = null
        routeOwner = null
    }

    /**
     * Taken by the navigation host; false if another request replaced it
     * meanwhile, or it waited too long and is gone.
     */
    @Synchronized
    fun consume(route: String): Boolean =
        _route.compareAndSet(route, null) && (routeOwner == null || routeOwner == currentOwner) &&
            clock() - openedAt in 0..LIFETIME_MS

    /**
     * The first run has just ended: a link to the guide that waited behind it
     * has been answered by the guide itself. Any other link goes on waiting.
     */
    fun firstRunFinished() {
        consume(Routes.Tutorial)
    }

    companion object {
        /** How long a link waits behind the gates: fifteen minutes. */
        const val LIFETIME_MS = 15L * 60 * 1000

        /** Where each `aireply://<screen>` leads. */
        fun routeFor(screen: AppScreen): String = when (screen) {
            AppScreen.HOME -> Routes.Home
            AppScreen.SUBSCRIPTION -> Routes.Subscription
            AppScreen.SETTINGS -> Routes.Settings
            AppScreen.NOTIFICATIONS -> Routes.settings(Routes.SectionNotifications)
            AppScreen.INBOX -> Routes.Inbox
            AppScreen.TEMPLATES -> Routes.Templates
            AppScreen.PROFILE -> Routes.Profile
            AppScreen.KEYBOARD, AppScreen.PERMISSIONS -> Routes.Permissions
            AppScreen.COMPOSE -> Routes.Compose
            AppScreen.ONBOARDING -> Routes.Tutorial
            AppScreen.PASTE_HELP -> Routes.PasteHelp
            // With the chat off the screen says so and offers the support page.
            AppScreen.SUPPORT -> Routes.Support
            // With purchases off the screen says so and leads to the plans: never Home.
            AppScreen.PURCHASE -> Routes.Purchase
        }

        /**
         * Whether a pending route may be applied now: only once the graph has
         * Home as its start, i.e. every gate including onboarding is behind.
         */
        fun canApply(startDestination: String): Boolean = startDestination == Routes.Home
    }
}
