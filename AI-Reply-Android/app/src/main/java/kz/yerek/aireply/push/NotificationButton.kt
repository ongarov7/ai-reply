package kz.yerek.aireply.push

import androidx.annotation.StringRes
import kz.yerek.aireply.R
import kz.yerek.aireply.data.BackendEnvironment

/** One label for the notification's one destination; it never supplies another URL. */
enum class NotificationButton(val code: String, @get:StringRes val labelRes: Int) {
    OPEN("open", R.string.push_action_open),
    DETAILS("details", R.string.push_action_details),
    PRO("pro", R.string.push_action_pro),
    SUBSCRIBE("subscribe", R.string.push_action_subscribe),
    RULES("rules", R.string.push_action_rules);

    companion object {
        fun from(code: String?, link: AppLink, environment: BackendEnvironment = BackendEnvironment.current): NotificationButton? {
            val button = entries.firstOrNull { it.code == code } ?: return null
            return when (button) {
                OPEN, DETAILS -> button.takeUnless { link == AppLink.None }
                PRO, SUBSCRIBE -> button.takeIf { link == AppLink.Screen(AppScreen.PURCHASE) }
                RULES -> {
                    val prefix = if (environment == BackendEnvironment.SANDBOX) "/sandbox" else ""
                    val page = "https://${AppLinks.WEB_HOST}$prefix/giveaway"
                    button.takeIf { link is AppLink.Web && (link.url == page || link.url.startsWith("$page?lang=")) }
                }
            }
        }
    }
}
