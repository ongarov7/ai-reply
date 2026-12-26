package kz.yerek.aireply.inbox

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kz.yerek.aireply.data.BackendEnvironment
import kz.yerek.aireply.data.account.ApiError
import kz.yerek.aireply.data.account.ApiException
import java.time.Instant

/**
 * Server history with account-scoped offline reads. Network work is serialized
 * per sign-in, not globally: a slow old account cannot block the next account.
 * Every commit checks the sign-in identity as well as the account ID, including
 * signing out and back into the same account while an old request is finishing.
 */
class InboxRepository(
    private val source: InboxDataSource,
    private val cache: InboxCache,
    private val environment: BackendEnvironment,
    private val scope: CoroutineScope,
    private val clock: () -> Instant = Instant::now
) {
    private class Session(val key: InboxCacheKey, var snapshot: InboxSnapshot) {
        val network = Mutex()
        var refreshing = false
        var refreshAgain = false
    }

    private val gate = Any()
    private var session: Session? = null
    private val _state = MutableStateFlow(InboxState())
    val state: StateFlow<InboxState> = _state.asStateFlow()

    /** An actual account transition immediately hides and removes the former account's cache. */
    fun selectAccount(userId: String?) = synchronized(gate) {
        val key = userId?.takeIf(String::isNotBlank)?.let { InboxCacheKey(environment.wireName, it) }
        if (session?.key == key && (key != null || _state.value.needsSignIn)) return@synchronized
        session?.let { cache.clear(it.key) }
        session = key?.let { Session(it, cache.load(it) ?: InboxSnapshot()) }
        _state.value = session?.snapshot?.toState() ?: InboxState()
    }

    fun onSignedIn(userId: String) { selectAccount(userId); onForeground() }
    fun onAccountLoaded(userId: String) { selectAccount(userId); onForeground() }
    fun onSignedOut(userInitiated: Boolean) {
        selectAccount(null)
        if (!userInitiated) synchronized(gate) {
            _state.value = _state.value.copy(error = InboxError.SESSION_EXPIRED)
        }
    }

    fun onForeground() { scope.launch { refresh() } }
    fun onPush() { scope.launch { refresh() } }

    /** Drop withdrawn offers even if the next refresh fails or the process is killed. */
    fun marketingConsentChanged(userId: String, enabled: Boolean) {
        synchronized(gate) {
            val owner = session?.takeIf { it.key.accountId == userId } ?: return
            if (!enabled) {
                val old = owner.snapshot
                val removedUnread = old.items.count { it.requiresConsentCheck && !it.isRead }
                val filtered = old.copy(
                    items = old.items.filterNot { it.requiresConsentCheck },
                    unreadCount = (old.unreadCount - removedUnread).coerceAtLeast(0)
                )
                // Invalidate responses from before the opt-out, including
                // pagination and detail. Keep pending idempotent reads.
                val replacement = Session(owner.key, filtered)
                session = replacement
                _state.value = filtered.toState()
                cache.clear(owner.key)
                persist(replacement)
            }
        }
        onForeground()
    }

    /** A refresh starts again at page one; a stale cursor never hides newly received messages. */
    suspend fun refresh() {
        val owner = current() ?: return
        synchronized(gate) {
            if (!isCurrent(owner)) return
            if (owner.refreshing) {
                owner.refreshAgain = true
                return
            }
            owner.refreshing = true
        }
        try {
            owner.network.withLock {
                if (!isCurrent(owner)) return@withLock
                update(owner) {
                    it.copy(isLoading = it.items.isEmpty(), isRefreshing = it.items.isNotEmpty(), error = null)
                }
                if (!flushPending(owner)) return@withLock
                val page = source.page(owner.key.accountId, PAGE_SIZE, null)
                synchronized(gate) {
                    if (!isCurrent(owner)) return@synchronized
                    val pending = owner.snapshot.pendingReads
                    val items = applyPending(page.items.distinctBy { it.id }, pending)
                    owner.snapshot = InboxSnapshot(items, page.nextCursor?.takeIf { it.isNotEmpty() },
                        pendingCount(page.unreadCount, pending, page.items, completePrefix = true), pending)
                    persist(owner)
                    _state.value = owner.snapshot.toState()
                }
            }
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (failure: Exception) {
            fail(owner, failure, missingMeansUnavailable = true)
        } finally {
            val again = synchronized(gate) {
                owner.refreshing = false
                (owner.refreshAgain && isCurrent(owner)).also { owner.refreshAgain = false }
            }
            update(owner) { it.copy(isLoading = false, isRefreshing = false) }
            // A push received after the current request's server snapshot gets
            // one additional pass, even when many delivery events arrive.
            if (again) scope.launch { refresh() }
        }
    }

    suspend fun loadMore() {
        val owner = current() ?: return
        // Capture the cursor before waiting: two quick taps may not load two
        // pages or repeat a request against a list refreshed in the meantime.
        val cursor = synchronized(gate) { owner.snapshot.nextCursor } ?: return
        owner.network.withLock {
            if (!isCurrent(owner) || owner.snapshot.nextCursor != cursor) return@withLock
            update(owner) { it.copy(isLoadingMore = true, error = null) }
            try {
                if (!flushPending(owner)) return@withLock
                val page = source.page(owner.key.accountId, PAGE_SIZE, cursor)
                synchronized(gate) {
                    if (!isCurrent(owner)) return@synchronized
                    val snapshot = owner.snapshot
                    val incoming = page.items.associateBy { it.id }
                    val existingIds = snapshot.items.mapTo(HashSet()) { it.id }
                    val merged = snapshot.items.map { incoming[it.id] ?: it } +
                        page.items.filter { it.id !in existingIds }.distinctBy { it.id }
                    // A server repeating its cursor is a broken page, not an infinite loop.
                    val next = page.nextCursor?.takeIf { it.isNotEmpty() && it != cursor }
                    owner.snapshot = snapshot.copy(items = applyPending(merged, snapshot.pendingReads),
                        nextCursor = next, unreadCount = pendingCount(page.unreadCount, snapshot.pendingReads, merged, completePrefix = true))
                    persist(owner)
                    _state.value = owner.snapshot.toState()
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (failure: Exception) {
                fail(owner, failure, missingMeansUnavailable = true)
            } finally {
                update(owner) { it.copy(isLoadingMore = false) }
            }
        }
    }

    /**
     * A push tap resolves server ownership before navigation. A missing item
     * returns null; offline and expired sessions also return null and expose a
     * localized state. Never fall back to unverified Intent contents here.
     */
    suspend fun lookup(id: String): NotificationItem? {
        if (id.isBlank()) return null
        val owner = current() ?: return null
        if (!isCurrent(owner)) return null
        // Detail is independent of history pagination and deferred reads. A tap
        // must never wait behind a page request which is timing out offline.
        return try {
            val item = source.detail(owner.key.accountId, id)
            synchronized(gate) {
                if (!isCurrent(owner)) return@synchronized null
                val pending = owner.snapshot.pendingReads
                val projected = applyPending(listOf(item), pending).single()
                val alreadyRead = owner.snapshot.items.firstOrNull { it.id == id }?.readAt
                // A parallel detail may have taken its server snapshot before
                // a read was acknowledged. Read state is monotonic per ID.
                val verified = if (!projected.isRead && alreadyRead != null) projected.copy(readAt = alreadyRead) else projected
                owner.snapshot = owner.snapshot.copy(items = owner.snapshot.items.map {
                    if (it.id == verified.id) verified else it
                })
                persist(owner)
                _state.value = _state.value.copy(items = owner.snapshot.items)
                verified
            }
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (failure: ApiException) {
            if (failure.error != ApiError.NotFound) fail(owner, failure)
            null
        } catch (failure: Exception) {
            fail(owner, failure)
            null
        }
    }

    /** Opening a history record marks reading, without reporting a push open. */
    suspend fun markRead(id: String) {
        if (id.isBlank()) return
        val owner = current() ?: return
        synchronized(gate) {
            if (!isCurrent(owner)) return
            val snapshot = owner.snapshot
            if (snapshot.pendingReads.any { id == it.id || id in it.coveredIds }) return
            val item = snapshot.items.firstOrNull { it.id == id }
            if (item?.isRead == true) return
            val operation = PendingInboxRead(id, at = clock().toString(),
                coveredIds = if (item != null) setOf(id) else emptySet())
            val pending = snapshot.pendingReads + operation
            owner.snapshot = snapshot.copy(items = applyPending(snapshot.items, listOf(operation)),
                unreadCount = (snapshot.unreadCount - if (item != null) 1 else 0).coerceAtLeast(0),
                pendingReads = pending)
            persist(owner)
            _state.value = owner.snapshot.toState()
        }
        owner.network.withLock { if (isCurrent(owner)) flushPending(owner) }
    }

    suspend fun markAllRead(throughId: String? = null) {
        val owner = current() ?: return
        synchronized(gate) {
            if (!isCurrent(owner)) return
            val snapshot = owner.snapshot
            val boundary = throughId ?: snapshot.items.firstOrNull()?.id ?: return
            val index = snapshot.items.indexOfFirst { it.id == boundary }
            // A queued UI action cannot choose a different boundary after a
            // refresh removed the row the person actually saw and tapped.
            if (index < 0) return
            if (snapshot.unreadCount == 0) return
            val newerUnread = snapshot.items.take(index).count { !it.isRead }
            val unknownPendingReads = snapshot.pendingReads.count { !it.through && it.coveredIds.isEmpty() }
            val operation = PendingInboxRead(boundary, through = true, at = clock().toString(),
                coveredIds = snapshot.items.drop(index).mapTo(LinkedHashSet()) { it.id },
                coveredUnreadCount = (snapshot.unreadCount - newerUnread - unknownPendingReads).coerceAtLeast(0))
            // Reads outside the loaded list may belong to a newer push. Its
            // server order is unknown, so never discard that deferred read.
            val remaining = snapshot.pendingReads.filterNot { it.id in operation.coveredIds }
            owner.snapshot = snapshot.copy(items = applyPending(snapshot.items, listOf(operation)),
                unreadCount = newerUnread, pendingReads = remaining + operation)
            persist(owner)
            _state.value = owner.snapshot.toState()
        }
        owner.network.withLock { if (isCurrent(owner)) flushPending(owner) }
    }

    /** Must hold this sign-in's network mutex; never holds [gate] across IO. */
    private suspend fun flushPending(owner: Session): Boolean {
        while (isCurrent(owner)) {
            val operation = synchronized(gate) { owner.snapshot.pendingReads.firstOrNull() } ?: return true
            try {
                val result = if (operation.through) source.readAll(owner.key.accountId, operation.id)
                    else source.read(owner.key.accountId, operation.id)
                synchronized(gate) {
                    if (!isCurrent(owner)) return false
                    val remaining = owner.snapshot.pendingReads.filterNot { it == operation }
                    owner.snapshot = owner.snapshot.copy(pendingReads = remaining,
                        unreadCount = pendingCount(result.unreadCount, remaining, owner.snapshot.items, completePrefix = false))
                    persist(owner)
                    _state.value = owner.snapshot.toState()
                }
            } catch (cancelled: CancellationException) {
                // Persisted before the call: a killed process retries an idempotent POST.
                throw cancelled
            } catch (failure: ApiException) {
                if (failure.error == ApiError.NotFound) {
                    // Retention may remove an old boundary. Do not let one
                    // missing message permanently block the remaining queue.
                    synchronized(gate) {
                        if (!isCurrent(owner)) return false
                        owner.snapshot = owner.snapshot.copy(pendingReads = owner.snapshot.pendingReads.filterNot { it == operation })
                        persist(owner)
                        _state.value = owner.snapshot.toState()
                    }
                    continue
                }
                fail(owner, failure)
                return false
            } catch (failure: Exception) {
                fail(owner, failure)
                return false
            }
        }
        return false
    }

    private fun fail(owner: Session, failure: Exception, missingMeansUnavailable: Boolean = false) = synchronized(gate) {
        if (!isCurrent(owner)) return@synchronized
        val error = (failure as? ApiException)?.error
        if (error == ApiError.Unauthorized || error == ApiError.AccountDisabled) {
            cache.clear(owner.key)
            session = null
            _state.value = InboxState(error = InboxError.SESSION_EXPIRED)
            return@synchronized
        }
        val reason = when {
            error == ApiError.Offline -> InboxError.OFFLINE
            error == ApiError.TimedOut || error == ApiError.ProviderTimeout -> InboxError.NETWORK
            error == ApiError.NotFound && missingMeansUnavailable -> InboxError.UNAVAILABLE
            else -> InboxError.REQUEST_FAILED
        }
        _state.value = _state.value.copy(error = reason, offline = reason == InboxError.OFFLINE,
            unavailable = reason == InboxError.UNAVAILABLE)
    }

    private fun current(): Session? = synchronized(gate) { session }
    private fun isCurrent(owner: Session): Boolean = synchronized(gate) { session === owner }
    private fun update(owner: Session, block: (InboxState) -> InboxState) = synchronized(gate) {
        if (session === owner) _state.value = block(_state.value)
    }
    private fun persist(owner: Session) { cache.save(owner.key, owner.snapshot) }

    companion object {
        private const val PAGE_SIZE = 20

        private fun InboxSnapshot.toState(): InboxState = InboxState(items = items, unreadCount = unreadCount,
            nextCursor = nextCursor, needsSignIn = false, pendingReadCount = pendingReads.size)

        private fun applyPending(items: List<NotificationItem>, pending: List<PendingInboxRead>): List<NotificationItem> {
            val boundaries = pending.filter { it.through }.associateWith { operation -> items.indexOfFirst { it.id == operation.id } }
            return items.mapIndexed { index, item ->
                val read = pending.firstOrNull { operation ->
                    operation.id == item.id || item.id in operation.coveredIds ||
                        (operation.through && (boundaries[operation] ?: -1).let { it >= 0 && index >= it })
                }
                if (!item.isRead && read != null) item.copy(readAt = read.at) else item
            }
        }

        private fun pendingCount(
            serverCount: Int,
            pending: List<PendingInboxRead>,
            items: List<NotificationItem>,
            completePrefix: Boolean
        ): Int {
            val through = pending.filter { it.through }
            if (through.isEmpty()) {
                return (serverCount - pending.flatMap { it.coveredIds }.distinct().size).coerceAtLeast(0)
            }
            val projected = applyPending(items, pending)
            val boundaryIndex = through.map { operation -> items.indexOfFirst { it.id == operation.id } }
                .filter { it >= 0 }.minOrNull()
            // A complete server prefix contains every row newer than a visible
            // boundary, so its remaining unread count is exact even while the
            // read-all request is still waiting or has failed offline.
            if (completePrefix && boundaryIndex != null) return projected.take(boundaryIndex).count { !it.isRead }

            val covered = through.flatMap { it.coveredIds }.toSet()
            val individual = pending.filterNot { it.through }.flatMap { it.coveredIds }.distinct().count { it !in covered }
            val estimate = (serverCount - (through.maxOfOrNull { it.coveredUnreadCount } ?: 0) - individual).coerceAtLeast(0)
            // Pagination can push the saved boundary outside this page. Known
            // newer unread rows must never disappear from the badge in that case.
            return maxOf(estimate, projected.count { !it.isRead && it.id !in covered })
        }
    }
}
