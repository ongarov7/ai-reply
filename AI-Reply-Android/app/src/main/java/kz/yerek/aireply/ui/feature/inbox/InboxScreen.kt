package kz.yerek.aireply.ui.feature.inbox

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowForward
import androidx.compose.material.icons.automirrored.filled.OpenInNew
import androidx.compose.material.icons.outlined.NotificationsNone
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.filter
import kz.yerek.aireply.R
import kz.yerek.aireply.inbox.InboxError
import kz.yerek.aireply.inbox.InboxState
import kz.yerek.aireply.inbox.NotificationItem
import kz.yerek.aireply.push.AppLinks
import kz.yerek.aireply.push.AppLink
import kz.yerek.aireply.push.NotificationButton
import kz.yerek.aireply.ui.common.AppScreen
import kz.yerek.aireply.ui.design.AppCard
import kz.yerek.aireply.ui.design.Layout
import kz.yerek.aireply.ui.design.LocalExtraColors
import kz.yerek.aireply.ui.design.Spacing

/**
 * Account history is independent of the Android notification permission.
 * All events are explicit user actions; opening a history item never records a push tap.
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun InboxScreen(
    state: InboxState,
    onBack: () -> Unit,
    onRefresh: () -> Unit,
    onLoadMore: () -> Unit,
    onRead: (String) -> Unit,
    onReadAll: (String) -> Unit,
    onOpenLink: (NotificationItem) -> Unit,
    onSignIn: () -> Unit,
    openedNotification: NotificationItem? = null,
    onOpenedNotificationDismissed: (String) -> Unit = {},
    onOpenSettings: () -> Unit = {}
) {
    val listState = rememberLazyListState()
    var selectedId by rememberSaveable { mutableStateOf<String?>(null) }
    val selected = openedNotification?.takeIf { it.id == selectedId }
        ?: state.items.firstOrNull { it.id == selectedId && !it.requiresConsentCheck }
    LaunchedEffect(openedNotification?.id) {
        openedNotification?.let { selectedId = it.id }
    }
    val selectionKey = selectedId
    LaunchedEffect(selectionKey, selected?.id) {
        if (selectionKey != null && selected == null && selectedId == selectionKey) selectedId = null
    }
    fun dismissSelected() {
        val dismissedId = selectedId
        selectedId = null
        if (dismissedId != null && dismissedId == openedNotification?.id) {
            onOpenedNotificationDismissed(dismissedId)
        }
    }
    val canLoadMore = state.nextCursor != null && !state.isLoadingMore &&
        !state.isRefreshing && !state.offline && !state.unavailable && !state.needsSignIn && state.error == null

    LaunchedEffect(listState, canLoadMore, state.nextCursor) {
        if (!canLoadMore) return@LaunchedEffect
        snapshotFlow {
            val layout = listState.layoutInfo
            layout.visibleItemsInfo.lastOrNull()?.index?.let { it >= layout.totalItemsCount - 3 } == true
        }.distinctUntilChanged().filter { it }.collect { onLoadMore() }
    }

    AppScreen(
        title = stringResource(R.string.inbox_title),
        onBack = onBack,
        scrollable = false,
        actions = {
            IconButton(onClick = onRefresh, enabled = !state.isRefreshing && !state.isLoading) {
                Icon(Icons.Outlined.Refresh, contentDescription = stringResource(R.string.inbox_refresh))
            }
            IconButton(onClick = onOpenSettings) {
                Icon(Icons.Outlined.Settings, contentDescription = stringResource(R.string.common_settings))
            }
        }
    ) { padding ->
        PullToRefreshBox(
            isRefreshing = state.isRefreshing,
            onRefresh = onRefresh,
            modifier = Modifier.fillMaxSize().padding(padding).consumeWindowInsets(padding)
        ) {
            LazyColumn(
                state = listState,
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(horizontal = Spacing.m, vertical = Spacing.s),
                verticalArrangement = Arrangement.spacedBy(Spacing.s),
                horizontalAlignment = Alignment.CenterHorizontally
            ) {
                if (state.items.isNotEmpty() && state.unreadCount > 0) {
                    item(key = "summary") {
                        FlowRow(
                            modifier = Modifier.widthIn(max = Layout.readableWidth).fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalArrangement = Arrangement.spacedBy(Spacing.xxs)
                        ) {
                            Text(
                                stringResource(R.string.inbox_unread_count, state.unreadCount),
                                style = MaterialTheme.typography.bodyMedium,
                                color = LocalExtraColors.current.textSecondary,
                                modifier = Modifier.padding(vertical = Spacing.s)
                            )
                            if (state.unreadCount > 0 && !state.unavailable && !state.needsSignIn) {
                                TextButton(
                                    onClick = { state.items.firstOrNull()?.id?.let(onReadAll) },
                                    enabled = !state.isLoading
                                ) {
                                    Text(
                                        stringResource(R.string.inbox_read_all),
                                        fontWeight = FontWeight.SemiBold
                                    )
                                }
                            }
                        }
                    }
                }

                if (state.needsSignIn || state.unavailable || state.error != null || state.offline) {
                    item(key = "status") {
                        InboxStatus(state, onRetry = onRefresh, onSignIn = onSignIn)
                    }
                }

                if (state.isLoading && state.items.isEmpty()) {
                    item(key = "loading") {
                        Column(
                            modifier = Modifier.fillMaxWidth().padding(Spacing.xl),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(Spacing.m)
                        ) {
                            CircularProgressIndicator()
                            Text(stringResource(R.string.inbox_loading), style = MaterialTheme.typography.bodyMedium)
                        }
                    }
                } else if (state.items.isEmpty() && !state.needsSignIn && !state.unavailable &&
                    state.error == null && !state.offline) {
                    item(key = "empty") {
                        AppCard(modifier = Modifier.widthIn(max = Layout.readableWidth).padding(top = Spacing.l)) {
                            Icon(
                                Icons.Outlined.NotificationsNone,
                                contentDescription = null,
                                tint = LocalExtraColors.current.textSecondary,
                                modifier = Modifier.size(32.dp)
                            )
                            Text(
                                stringResource(R.string.inbox_empty_title),
                                style = MaterialTheme.typography.titleMedium,
                                modifier = Modifier.padding(top = Spacing.s)
                            )
                            Text(
                                stringResource(R.string.inbox_empty_body),
                                style = MaterialTheme.typography.bodyMedium,
                                color = LocalExtraColors.current.textSecondary,
                                modifier = Modifier.padding(top = Spacing.xs)
                            )
                        }
                    }
                }

                items(state.items, key = { "notification:${it.id}" }) { notification ->
                    NotificationCard(item = notification) {
                        // Only the checked detail may open an offer or mark it read.
                        if (!notification.requiresConsentCheck) onRead(notification.id)
                        if (notification.requiresConsentCheck || AppLinks.parse(notification.link) != AppLink.None) {
                            onOpenLink(notification)
                        } else {
                            selectedId = notification.id
                        }
                    }
                }

                if (state.pendingReadCount > 0) {
                    item(key = "pending") {
                        Text(
                            stringResource(R.string.inbox_pending_reads),
                            modifier = Modifier.widthIn(max = Layout.readableWidth).fillMaxWidth()
                                .semantics { liveRegion = LiveRegionMode.Polite },
                            style = MaterialTheme.typography.bodySmall,
                            color = LocalExtraColors.current.textSecondary
                        )
                    }
                }

                if (state.isLoadingMore) {
                    item(key = "loadingMore") {
                        Box(Modifier.fillMaxWidth().padding(Spacing.m), contentAlignment = Alignment.Center) {
                            CircularProgressIndicator(Modifier.size(24.dp), strokeWidth = 2.dp)
                        }
                    }
                } else if (state.nextCursor != null && !state.unavailable && !state.needsSignIn) {
                    item(key = "loadMore") {
                        TextButton(onClick = onLoadMore, enabled = !state.isRefreshing) {
                            Text(stringResource(R.string.inbox_load_more))
                        }
                    }
                }
            }
        }
    }

    selected?.let { item ->
        NotificationDialog(
            item = item,
            onDismiss = ::dismissSelected,
            onOpenLink = {
                dismissSelected()
                onOpenLink(item)
            }
        )
    }
}

@Composable
private fun InboxStatus(state: InboxState, onRetry: () -> Unit, onSignIn: () -> Unit) {
    val message = when {
        state.needsSignIn -> R.string.inbox_sign_in_body
        state.unavailable || state.error == InboxError.UNAVAILABLE -> R.string.inbox_unavailable
        state.offline || state.error == InboxError.OFFLINE ->
            if (state.items.isEmpty()) R.string.inbox_offline_empty else R.string.inbox_offline_cached
        else -> R.string.inbox_load_failed
    }
    AppCard(modifier = Modifier.widthIn(max = Layout.readableWidth).semantics { liveRegion = LiveRegionMode.Polite }) {
        Text(stringResource(message), style = MaterialTheme.typography.bodyMedium)
        TextButton(onClick = if (state.needsSignIn) onSignIn else onRetry) {
            Text(stringResource(if (state.needsSignIn) R.string.inbox_sign_in else R.string.inbox_retry))
        }
    }
}

@Composable
private fun NotificationCard(item: NotificationItem, onSelect: () -> Unit) {
    val readStatus = stringResource(if (item.isRead) R.string.inbox_read else R.string.inbox_unread)
    val destination = AppLinks.parse(item.link)
    val action = if (destination == AppLink.None) stringResource(R.string.inbox_read_message) else inboxActionText(item)
    AppCard(
        modifier = Modifier.widthIn(max = Layout.readableWidth)
            .semantics { stateDescription = readStatus }
            .clickable(onClickLabel = action, onClick = onSelect)
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(Spacing.s)) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(Spacing.xs)
            ) {
                if (!item.isRead) {
                    Box(Modifier.size(9.dp).clip(CircleShape).background(MaterialTheme.colorScheme.primary))
                }
                NotificationDate(item.createdAt)
            }
            Text(
                item.title,
                style = MaterialTheme.typography.titleMedium,
                modifier = Modifier.semantics { heading() }
            )
            Text(item.body, style = MaterialTheme.typography.bodyLarge)
            TextButton(
                onClick = onSelect,
                contentPadding = PaddingValues(vertical = Spacing.xs)
            ) {
                Text(action, fontWeight = FontWeight.SemiBold)
                Icon(
                    if (destination is AppLink.Web) Icons.AutoMirrored.Filled.OpenInNew else Icons.AutoMirrored.Filled.ArrowForward,
                    contentDescription = null,
                    modifier = Modifier.padding(start = Spacing.xs).size(18.dp)
                )
            }
        }
    }
}

@Composable
private fun NotificationDate(createdAt: String) {
    val locale = LocalConfiguration.current.locales[0]
    Text(
        formatInboxTime(createdAt, locale) ?: stringResource(R.string.inbox_unknown_date),
        style = MaterialTheme.typography.bodySmall,
        color = LocalExtraColors.current.textSecondary
    )
}

@Composable
private fun NotificationDialog(item: NotificationItem, onDismiss: () -> Unit, onOpenLink: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(item.title) },
        text = {
            Column(
                modifier = Modifier.heightIn(max = (LocalConfiguration.current.screenHeightDp * .5f).dp)
                    .verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(Spacing.s)
            ) {
                Text(item.body, style = MaterialTheme.typography.bodyLarge)
                NotificationDate(item.createdAt)
            }
        },
        confirmButton = {
            if (!item.link.isNullOrBlank()) {
                TextButton(onClick = onOpenLink) { Text(inboxActionText(item)) }
            } else {
                TextButton(onClick = onDismiss) { Text(stringResource(R.string.inbox_close)) }
            }
        },
        dismissButton = {
            if (!item.link.isNullOrBlank()) {
                TextButton(onClick = onDismiss) { Text(stringResource(R.string.inbox_close)) }
            }
        }
    )
}

@Composable
private fun inboxActionText(item: NotificationItem): String = stringResource(
    NotificationButton.from(item.button, AppLinks.parse(item.link)).let { it?.labelRes }
        ?: R.string.push_action_open
)
