package kz.yerek.aireply.ui.navigation

import android.content.ActivityNotFoundException
import android.content.Intent
import android.net.Uri
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation.NavHostController
import androidx.navigation.NavType
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController
import androidx.navigation.navArgument
import kz.yerek.aireply.BuildConfig
import kz.yerek.aireply.MainActivity
import kz.yerek.aireply.R
import kotlinx.coroutines.launch
import kz.yerek.aireply.ui.LocalServices
import kz.yerek.aireply.ui.feature.account.AccountController
import kz.yerek.aireply.ui.feature.account.CodeSignInScreen
import kz.yerek.aireply.ui.feature.account.RegistrationStepScreen
import kz.yerek.aireply.ui.feature.account.LegalConsentScreen
import kz.yerek.aireply.ui.feature.account.LinkSignInDialog
import kz.yerek.aireply.ui.feature.account.PurchaseScreen
import kz.yerek.aireply.ui.feature.account.SignInScreen
import kz.yerek.aireply.ui.feature.account.SubscriptionScreen
import kz.yerek.aireply.ui.feature.account.VerifyCodeScreen
import kz.yerek.aireply.ui.feature.compose.ComposeScreen
import kz.yerek.aireply.ui.feature.home.HomeScreen
import kz.yerek.aireply.ui.feature.inbox.InboxScreen
import kz.yerek.aireply.ui.feature.hours.WorkingHoursScreen
import kz.yerek.aireply.ui.feature.onboarding.OnboardingFlow
import kz.yerek.aireply.ui.feature.onboarding.OnboardingMode
import kz.yerek.aireply.ui.feature.onboarding.OnboardingScreen
import kz.yerek.aireply.ui.feature.profile.ProfileScreen
import kz.yerek.aireply.ui.feature.settings.SettingsScreen
import kz.yerek.aireply.ui.feature.setup.KeyboardSetupScreen
import kz.yerek.aireply.ui.feature.setup.PasteHelpScreen
import kz.yerek.aireply.ui.feature.setup.KeyboardTutorialScreen
import kz.yerek.aireply.ui.feature.setup.PermissionsScreen
import kz.yerek.aireply.ui.feature.support.SupportChatScreen
import kz.yerek.aireply.ui.feature.templates.TemplateEditorScreen
import kz.yerek.aireply.ui.feature.templates.TemplateListScreen

/**
 * The gates, then the graph.
 *
 * A screen asked for from outside — a tapped notification — waits in
 * [PendingNavigation] while any gate (legal consent, sign-in, the
 * registration step, onboarding) is showing, and is opened on top of Home
 * once they are all behind. It never skips one.
 *
 * @param debugScreen DEBUG builds only: open the first run
 *   ([MainActivity.DEBUG_SCREEN_ONBOARDING]) or one of [Routes.Reviewable]
 *   straight away, before sign-in, so it can be reviewed on an emulator
 *   without an account.
 */
@Composable
fun AppNavHost(debugScreen: String? = null) {
    val services = LocalServices.current
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    val lifecycle = LocalLifecycleOwner.current.lifecycle

    val accountState by services.account.state.collectAsStateWithLifecycle()
    val inboxState by services.inbox.state.collectAsStateWithLifecycle()
    var completingRegistration by rememberSaveable { mutableStateOf(false) }
    var signIns by rememberSaveable { mutableIntStateOf(0) }
    var reviewingOnboarding by rememberSaveable {
        mutableStateOf(BuildConfig.DEBUG && debugScreen == MainActivity.DEBUG_SCREEN_ONBOARDING)
    }
    val reviewRoute = debugScreen?.takeIf { BuildConfig.DEBUG && it in Routes.Reviewable }

    // Onboarding is per device: the keyboard is enabled per phone, so the
    // version lives in device storage that is never restored from a backup.
    // A profile that finished the old onboarding counts as version 1.
    var needsOnboarding by remember {
        mutableStateOf(
            OnboardingFlow.needsOnboarding(
                OnboardingFlow.completedVersion(
                    stored = services.deviceState.completedOnboardingVersion,
                    legacyCompleted = services.configuration.profile.hasCompletedOnboarding
                )
            )
        )
    }

    LaunchedEffect(Unit) { services.account.bootstrap() }

    // The step belongs to the session that opened it, and goes when that one does.
    LaunchedEffect(accountState.phase) {
        if (accountState.phase is AccountController.Phase.SignedOut) completingRegistration = false
    }

    fun signedIn(isNewUser: Boolean) {
        completingRegistration = isNewUser
        signIns++
    }

    if (reviewingOnboarding) {
        OnboardingScreen(mode = OnboardingMode.FIRST_RUN, onFinished = {
            reviewingOnboarding = false
            needsOnboarding = false
        })
        return
    }

    when {
            reviewRoute != null -> Unit
            !accountState.bootstrapComplete -> {
                Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                    CircularProgressIndicator()
                }
                return
            }
            !accountState.hasAcceptedLegal -> {
                LegalConsentScreen()
                return
            }
            // Signing out on the consent screen in front of it leaves nobody to register.
            completingRegistration && accountState.isSignedIn -> {
                RegistrationStepScreen(onFinished = { completingRegistration = false })
                return
            }
            accountState.phase is AccountController.Phase.SignedOut -> {
                SignInScreen(onSignedIn = ::signedIn)
                return
            }
            accountState.phase is AccountController.Phase.EnteringIdentifier -> {
                val phase = accountState.phase as AccountController.Phase.EnteringIdentifier
                CodeSignInScreen(delivery = phase.delivery)
                return
            }
            accountState.phase is AccountController.Phase.AwaitingCode -> {
                val phase = accountState.phase as AccountController.Phase.AwaitingCode
                VerifyCodeScreen(
                    phase = phase,
                    onVerified = ::signedIn
                )
                return
            }
    }

    // Remembered here, past the gates: a gate that comes back in front of the
    // graph takes the back stack with it, so Home starts from its root next
    // time, whoever signs in. A stack saved before the process died was never
    // composed to be taken; the key, one per sign-in, keeps it from coming back.
    val navController = key(signIns) { rememberNavController() }
    val start = reviewRoute ?: if (needsOnboarding) Routes.Onboarding else Routes.Home

    if (!needsOnboarding && reviewRoute == null) {
        val phoneToLink = accountState.pendingWhatsAppLink
        val method = if (phoneToLink != null) {
            AccountController.CodeDelivery.WhatsApp
        } else {
            accountState.pendingContactOffer
        }
        val user = accountState.user
        val eligible = when (method) {
            AccountController.CodeDelivery.Email -> accountState.canLinkEmail
            AccountController.CodeDelivery.WhatsApp -> accountState.canLinkWhatsApp
            null -> false
        }
        if (user != null && method != null && eligible &&
            (phoneToLink != null || !services.deviceState.isContactLinkOfferDismissed(user.id, method.name))
        ) {
            LinkSignInDialog(
                delivery = method,
                initialPhone = phoneToLink?.takeIf(String::isNotEmpty) ?: user.phone.orEmpty(),
                optionalOffer = true,
                onDismiss = {
                    if (services.account.state.value.user?.id == user.id) {
                        services.deviceState.dismissContactLinkOffer(user.id, method.name)
                        services.account.dismissContactLinkOffer()
                    }
                }
            )
        }
    }

    NavHost(navController = navController, startDestination = start) {

        composable(Routes.Onboarding) {
            OnboardingScreen(mode = OnboardingMode.FIRST_RUN, onFinished = {
                services.navigation.firstRunFinished()
                needsOnboarding = false
            })
        }

        // Settings and aireply://onboarding: always the tutorial, which can be closed at any step.
        composable(Routes.Tutorial) {
            OnboardingScreen(mode = OnboardingMode.TUTORIAL, onFinished = navController::popBackStack)
        }

        composable(Routes.Home) {
            HomeScreen(
                unreadNotifications = inboxState.unreadCount,
                onOpenInbox = { navController.navigate(Routes.Inbox) },
                onOpen = { route -> navController.navigate(route) }
            )
        }

        composable(Routes.Inbox) {
            val message by services.notificationOpens.message.collectAsStateWithLifecycle()
            LaunchedEffect(lifecycle) {
                lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) { services.inbox.refresh() }
            }
            InboxScreen(
                state = inboxState,
                onBack = navController::popBackStack,
                onRefresh = { scope.launch { services.inbox.refresh() } },
                onLoadMore = { scope.launch { services.inbox.loadMore() } },
                onRead = { id -> scope.launch { services.inbox.markRead(id) } },
                onReadAll = { throughId -> scope.launch { services.inbox.markAllRead(throughId) } },
                onOpenLink = { item ->
                    services.inboxAccountId?.let { services.notificationOpens.openHistoryLink(item, it) }
                },
                onSignIn = { scope.launch { services.account.signOut() } },
                openedNotification = message,
                onOpenedNotificationDismissed = services.notificationOpens::dismissMessage,
                onOpenSettings = { navController.navigate(Routes.settings(Routes.SectionNotifications)) }
            )
        }

        composable(Routes.Compose) {
            ComposeScreen(onBack = navController::popBackStack, onOpen = { route -> navController.navigate(route) })
        }
        composable(Routes.Profile) { ProfileScreen(onBack = navController::popBackStack) }
        composable(Routes.WorkingHours) { WorkingHoursScreen(onBack = navController::popBackStack) }
        composable(Routes.KeyboardSetup) { KeyboardSetupScreen(onBack = navController::popBackStack) }
        composable(Routes.Subscription) {
            SubscriptionScreen(onBack = navController::popBackStack, onBuy = { navController.navigate(Routes.Purchase) })
        }
        composable(Routes.Purchase) {
            PurchaseScreen(
                onBack = navController::popBackStack,
                onOpenPlans = {
                    // From the plan screen, back there; from anywhere else, on to it.
                    if (!navController.popBackStack(Routes.Subscription, inclusive = false)) {
                        navController.navigate(Routes.Subscription)
                    }
                }
            )
        }
        composable(Routes.Permissions) {
            PermissionsScreen(
                onBack = navController::popBackStack,
                onOpen = { route -> navController.navigate(route) }
            )
        }
        composable(Routes.PasteHelp) { PasteHelpScreen(onBack = navController::popBackStack) }
        composable(Routes.VideoTutorial) { KeyboardTutorialScreen(onBack = navController::popBackStack) }
        composable(Routes.Support) { SupportChatScreen(onBack = navController::popBackStack) }

        composable(Routes.Templates) {
            TemplateListScreen(
                onBack = navController::popBackStack,
                onEdit = { id -> navController.navigate(Routes.templateEditor(id)) }
            )
        }

        composable(Routes.TemplateEditorPattern) { entry ->
            val id = entry.arguments?.getString(Routes.TemplateEditorArg).orEmpty()
            TemplateEditorScreen(templateId = id, onBack = navController::popBackStack)
        }

        composable(
            route = Routes.SettingsPattern,
            arguments = listOf(
                navArgument(Routes.SettingsSectionArg) {
                    type = NavType.StringType
                    nullable = true
                    defaultValue = null
                }
            )
        ) { entry ->
            SettingsScreen(
                onBack = navController::popBackStack,
                onOpen = { route -> navController.navigate(route) },
                focusSection = entry.arguments?.getString(Routes.SettingsSectionArg)
            )
        }
    }

    // Reached only with every gate behind: a pending link opens now. During
    // onboarding the start is not Home yet, and the link keeps waiting.
    val pending by services.navigation.route.collectAsStateWithLifecycle()
    LaunchedEffect(pending, start) {
        val route = pending ?: return@LaunchedEffect
        if (!PendingNavigation.canApply(start)) return@LaunchedEffect
        if (services.navigation.consume(route)) navController.openFromOutside(route)
    }

    val notificationTap by services.notificationOpens.pending.collectAsStateWithLifecycle()
    LaunchedEffect(notificationTap, start, accountState.user?.id, accountState.isSignedIn) {
        val request = notificationTap ?: return@LaunchedEffect
        val userId = services.inboxAccountId ?: return@LaunchedEffect
        if (PendingNavigation.canApply(start)) services.notificationOpens.process(request, userId)
    }

    val pendingWeb by services.navigation.pendingWeb.collectAsStateWithLifecycle()
    LaunchedEffect(pendingWeb, start) {
        val request = pendingWeb ?: return@LaunchedEffect
        if (!PendingNavigation.canApply(start) || !services.navigation.consumeWeb(request)) return@LaunchedEffect
        try {
            context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(request.url)).addCategory(Intent.CATEGORY_BROWSABLE))
        } catch (_: ActivityNotFoundException) {
            services.notificationOpens.browserUnavailable()
        } catch (_: SecurityException) {
            services.notificationOpens.browserUnavailable()
        }
    }

    val openProblem by services.notificationOpens.problem.collectAsStateWithLifecycle()
    openProblem?.let { problem ->
        AlertDialog(
            onDismissRequest = services.notificationOpens::dismissProblem,
            title = { Text(stringResource(R.string.inbox_title)) },
            text = { Text(stringResource(if (problem == NotificationOpenCoordinator.Problem.UNSAFE_LINK)
                R.string.inbox_link_unavailable else R.string.inbox_open_failed)) },
            confirmButton = {
                TextButton(onClick = services.notificationOpens::dismissProblem) {
                    Text(stringResource(R.string.inbox_close))
                }
            }
        )
    }
}

/** Opens [route] on top of Home: the back button then leads to Home, never out of the app. */
private fun NavHostController.openFromOutside(route: String) {
    if (route == Routes.Home) {
        popBackStack(Routes.Home, inclusive = false)
        return
    }
    navigate(route) {
        popUpTo(Routes.Home) { inclusive = false }
        launchSingleTop = true
    }
}
