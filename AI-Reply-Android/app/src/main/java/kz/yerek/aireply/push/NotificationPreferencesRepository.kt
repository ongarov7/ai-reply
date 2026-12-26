package kz.yerek.aireply.push

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kz.yerek.aireply.platform.ReplyLog
import java.util.concurrent.atomic.AtomicLong

/**
 * The signed-in user's notification categories, for the Settings switches.
 *
 * Хабарлама санаттары: ауыстырғыш бірден өзгереді, сервер қабылдамаса — кері қайтады.
 *
 * A switch moves the moment it is tapped (optimistic) and moves back if the
 * server refuses or cannot be reached. Changes go out one at a time, each
 * naming only its own category, so two quick taps cannot overwrite each other,
 * and the account it was made for, so it can never land on another one.
 */
class NotificationPreferencesRepository(
    private val api: NotificationPreferencesApi,
    /** The signed-in account, when known. */
    private val accountId: () -> String? = { null },
    private val onMarketingConsentChanged: (String, Boolean) -> Unit = { _, _ -> }
) {

    data class State(
        /** What the server last said, or null before the first answer. */
        val server: Map<String, Boolean>? = null,
        val optional: Set<String> = emptySet(),
        /** Taps the server has not confirmed yet; they win over [server] on screen. */
        val pending: Map<String, Boolean> = emptyMap(),
        val loading: Boolean = false,
        /** The last load or change failed (the switch was put back). */
        val failed: Boolean = false
    ) {
        val isLoaded: Boolean get() = server != null

        /**
         * What the server or a pending tap says; for a category neither has
         * spoken about, on - except offers, which wait for the user to opt in.
         */
        fun isOn(category: String): Boolean =
            pending[category] ?: server?.get(category) ?: (category !in OFF_BY_DEFAULT)

        /**
         * Security, and anything the server does not list as optional, cannot
         * be switched off. Until it has answered only security is sure to be.
         */
        fun isLocked(category: String): Boolean = if (isLoaded) category !in optional else category == SECURITY
    }

    companion object {
        const val MARKETING = "marketing"
        private const val SECURITY = "security"

        /** Marketing is opt-in: never on before the user switched it on. */
        val OFF_BY_DEFAULT = setOf(MARKETING)
    }

    private val _state = MutableStateFlow(State())
    val state: StateFlow<State> = _state.asStateFlow()

    private val writes = Mutex()
    private val generation = AtomicLong()

    suspend fun load() {
        val epoch = generation.get()
        val owner = accountId()
        fun current() = epoch == generation.get() && accountId() == owner
        _state.update { it.copy(loading = true, failed = false) }
        try {
            val result = api.load()
            _state.update {
                if (!current()) return@update it
                it.copy(
                    server = result.preferences,
                    optional = result.optional.toSet(),
                    loading = false
                )
            }
        } catch (cancelled: CancellationException) {
            _state.update { if (current()) it.copy(loading = false) else it }
            throw cancelled
        } catch (failure: Exception) {
            ReplyLog.warn(failure) { "notification preferences not loaded" }
            _state.update { if (current()) it.copy(loading = false, failed = true) else it }
        }
    }

    /**
     * Switches [category]; true when the server kept the change. A locked
     * category is refused locally, without a request.
     */
    suspend fun set(category: String, enabled: Boolean): Boolean {
        if (_state.value.isLocked(category)) return false
        // Read now: a change waiting for its turn still belongs to whoever made it.
        val owner = accountId()
        val epoch = generation.get()
        fun current() = epoch == generation.get() && accountId() == owner
        _state.update { it.copy(pending = it.pending + (category to enabled), failed = false) }
        return writes.withLock {
            if (!current()) return@withLock false
            try {
                val result = api.update(mapOf(category to enabled), owner)
                _state.update {
                    // Signed out or another account meanwhile: this answer is not theirs.
                    if (!current()) return@update it
                    it.copy(
                        server = result.preferences,
                        optional = result.optional.toSet().ifEmpty { it.optional },
                        pending = it.pending.withoutIf(category, enabled)
                    )
                }
                // Optimistic UI and failed or stale writes cannot alter the
                // feed. Only the server's confirmed value affects this owner.
                if (category == MARKETING && owner != null && current()) {
                    onMarketingConsentChanged(owner, result.preferences[MARKETING] == true)
                }
                true
            } catch (cancelled: CancellationException) {
                _state.update { if (current()) it.copy(pending = it.pending.withoutIf(category, enabled)) else it }
                throw cancelled
            } catch (failure: Exception) {
                ReplyLog.warn(failure) { "notification preference not saved" }
                // Rolled back: the switch shows the server's value again.
                _state.update {
                    if (!current()) it
                    else it.copy(pending = it.pending.withoutIf(category, enabled), failed = true)
                }
                false
            }
        }
    }

    /** Signed out: nothing of the previous account stays on screen. */
    fun clear() {
        generation.incrementAndGet()
        _state.value = State()
    }

    /**
     * Uses the preferences a signed-in installation registration answered
     * with. Only once loaded: that answer does not say which are optional.
     */
    fun adopt(preferences: Map<String, Boolean>) {
        _state.update { if (it.loading || !it.isLoaded) it else it.copy(server = preferences) }
    }

    private fun Map<String, Boolean>.withoutIf(category: String, value: Boolean): Map<String, Boolean> =
        if (this[category] == value) this - category else this
}
