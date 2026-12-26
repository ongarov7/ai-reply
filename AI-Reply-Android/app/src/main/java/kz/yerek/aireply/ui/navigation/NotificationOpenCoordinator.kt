package kz.yerek.aireply.ui.navigation

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import kz.yerek.aireply.inbox.NotificationItem
import kz.yerek.aireply.push.AppLink
import kz.yerek.aireply.push.AppLinks
import java.util.concurrent.atomic.AtomicLong

/** A system tap waits for sign-in and navigation, then resolves ownership on the server. */
class NotificationOpenCoordinator(
    private val lookup: suspend (String) -> NotificationItem?,
    private val markRead: suspend (String) -> Unit,
    private val navigation: PendingNavigation,
    private val scope: CoroutineScope,
    private val clock: () -> Long = System::currentTimeMillis
) {
    data class Request(
        val sequence: Long,
        val notificationId: String?,
        val owner: String?,
        val at: Long,
        val fromHistory: Boolean = false
    )
    enum class Problem { UNAVAILABLE, UNSAFE_LINK, NO_BROWSER }

    private val sequence = AtomicLong()
    private val _pending = MutableStateFlow<Request?>(null)
    val pending: StateFlow<Request?> = _pending.asStateFlow()
    private val _message = MutableStateFlow<NotificationItem?>(null)
    val message: StateFlow<NotificationItem?> = _message.asStateFlow()
    private val _problem = MutableStateFlow<Problem?>(null)
    val problem: StateFlow<Problem?> = _problem.asStateFlow()
    private val lock = Any()
    private var currentUserId: String? = null
    private var accountKnown = false
    private var accountGeneration = 0L
    private var consentRevision = 0L
    private data class Tap(val notificationId: String?, val at: Long)
    private val consumed = LinkedHashSet<Tap>()

    fun enqueue(notificationId: String?, owner: String?, at: Long = clock()): Unit = synchronized(lock) {
        if (clock() - at !in 0..PendingNavigation.LIFETIME_MS) return
        if (Tap(notificationId, at) in consumed) return
        if (accountKnown && owner != null && owner != currentUserId) return
        _message.value = null
        _problem.value = null
        val existing = _pending.value
        // Saved Activity state or recomposition may hand the same tap back.
        if (existing != null && existing.notificationId == notificationId && existing.at == at) return
        _pending.value = Request(sequence.incrementAndGet(), notificationId,
            owner ?: currentUserId.takeIf { accountKnown }, at)
    }

    fun accountChanged(userId: String): Unit = synchronized(lock) {
        if (accountKnown && currentUserId != userId) {
            accountGeneration++
            // Serialize with the final navigation commit too. The observer's
            // earlier navigation callback may have raced an old lookup.
            navigation.clear()
            _message.value = null
            _problem.value = null
        }
        currentUserId = userId
        accountKnown = true
        navigation.accountChanged(userId)
        val request = _pending.value ?: return
        if (request.owner != null && request.owner != userId) {
            rememberConsumed(request)
            _pending.value = null
        }
        else if (request.owner == null) _pending.compareAndSet(request, request.copy(owner = userId))
    }

    fun clear() = synchronized(lock) {
        accountGeneration++
        currentUserId = null
        accountKnown = true
        navigation.clear()
        navigation.accountChanged(null)
        _pending.value?.let(::rememberConsumed)
        _pending.value = null
        _message.value = null
        _problem.value = null
    }

    fun dismissProblem() { _problem.value = null }
    fun dismissMessage(id: String) { _message.value?.takeIf { it.id == id }?.let { _message.compareAndSet(it, null) } }
    fun browserUnavailable() { _problem.value = Problem.NO_BROWSER }

    fun marketingRevoked(userId: String): Unit = synchronized(lock) {
        if (accountKnown && currentUserId != userId) return
        consentRevision++
        if (_pending.value?.fromHistory == true) _pending.value = null
        if (_message.value?.requiresConsentCheck == true) _message.value = null
    }

    /** Called only past all gates. Analytics and read POSTs never delay navigation. */
    suspend fun process(request: Request, userId: String) {
        val bound: Request
        val generation: Long
        val consent: Long
        synchronized(lock) {
            if (_pending.value != request) return
            if (clock() - request.at !in 0..PendingNavigation.LIFETIME_MS ||
                (request.owner != null && request.owner != userId) ||
                (accountKnown && currentUserId != userId)) {
                rememberConsumed(request)
                _pending.compareAndSet(request, null)
                return
            }
            // Binding BEFORE the first suspension is essential: an account
            // callback may have run before this request was enqueued.
            currentUserId = userId
            accountKnown = true
            bound = if (request.owner == null) request.copy(owner = userId) else request
            _pending.compareAndSet(request, bound)
            generation = accountGeneration
            consent = consentRevision
        }
        val item = try {
            bound.notificationId?.let { lookup(it) }?.takeIf { it.id == bound.notificationId }
        } catch (cancelled: CancellationException) {
            // The owner-bound request survives Activity recreation. A new
            // collector resumes it; cancellation never opens a fallback page.
            throw cancelled
        } catch (_: Exception) {
            null
        }
        synchronized(lock) {
            if (generation != accountGeneration || currentUserId != userId ||
                !_pending.compareAndSet(bound, null)) return
            rememberConsumed(bound)
            if (item == null || (item.requiresConsentCheck && consent != consentRevision)) {
                if (!bound.fromHistory) navigation.open(Routes.Inbox)
                if (bound.notificationId != null) _problem.value = Problem.UNAVAILABLE
                return
            }
            when (val link = AppLinks.parse(item.link)) {
                is AppLink.Screen -> navigation.open(link.screen)
                is AppLink.Web -> navigation.openWeb(link.url, userId)
                AppLink.None -> {
                    _message.value = item
                    if (!bound.fromHistory) navigation.open(Routes.Inbox)
                    if (!item.link.isNullOrBlank()) _problem.value = Problem.UNSAFE_LINK
                }
            }
            scope.launch {
                if (!synchronized(lock) { generation == accountGeneration && currentUserId == userId }) return@launch
                try {
                    markRead(item.id)
                } catch (cancelled: CancellationException) {
                    throw cancelled
                } catch (_: Exception) {
                    // The repository keeps idempotent pending reads. A failed
                    // POST must never undo or delay the already queued target.
                }
            }
        }
    }

    /** A history link is intentionally repeatable and never records /notifications/opened. */
    fun openHistoryLink(item: NotificationItem, userId: String): Unit = synchronized(lock) {
        if (accountKnown && currentUserId != userId) return
        // A cached offer can have been withdrawn since the last page load.
        // Reuse the authenticated lookup and ownership checks, never the
        // push analytics path. Even a repeat tap needs a fresh decision.
        if (item.requiresConsentCheck) {
            _message.value = null
            _problem.value = null
            _pending.value = Request(sequence.incrementAndGet(), item.id, userId, clock(), fromHistory = true)
            return
        }
        if (_pending.value?.fromHistory == true) _pending.value = null
        when (val link = AppLinks.parse(item.link)) {
            is AppLink.Screen -> navigation.open(link.screen)
            is AppLink.Web -> navigation.openWeb(link.url, userId)
            AppLink.None -> _problem.value = Problem.UNSAFE_LINK
        }
    }

    private fun rememberConsumed(request: Request) {
        consumed += Tap(request.notificationId, request.at)
        while (consumed.size > 128) consumed.remove(consumed.first())
    }
}
