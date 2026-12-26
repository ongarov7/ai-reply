package kz.yerek.aireply.ui.navigation

/**
 * Every destination, as one closed set.
 *
 * Mirrors the iOS navigation exactly: onboarding runs once, Home is the root
 * afterwards, and everything else is pushed from Home or from Settings.
 */
object Routes {
    const val Onboarding = "onboarding"
    /** The onboarding again, from Settings, without resetting anything. */
    const val Tutorial = "tutorial"
    const val Home = "home"
    const val Compose = "compose"
    const val Profile = "profile"
    const val Templates = "templates"
    const val TemplateEditor = "template"
    const val WorkingHours = "hours"
    const val Settings = "settings"
    const val KeyboardSetup = "setup"
    const val Subscription = "subscription"
    /** «Настройка клавиатуры и разрешений» on its own screen. */
    const val Permissions = "permissions"
    /** How paste works on Android. */
    const val PasteHelp = "paste_help"
    const val VideoTutorial = "video_tutorial"
    /** «Докупить ответы»: packs and the pass through Google Play. */
    const val Purchase = "purchase"
    /** «Чат с оператором». */
    const val Support = "support"
    const val Inbox = "inbox"

    /** DEBUG builds: the screens that can be opened before sign-in for a review (see MainActivity). */
    val Reviewable = setOf(Home, Settings, Compose, Permissions, PasteHelp, VideoTutorial, KeyboardSetup, Profile, Templates, WorkingHours, Subscription, Purchase, Support, Inbox)

    fun templateEditor(id: String) = "$TemplateEditor/$id"
    const val TemplateEditorPattern = "$TemplateEditor/{id}"
    const val TemplateEditorArg = "id"

    /**
     * Settings takes an optional section to scroll to; plain [Settings] still
     * matches, because the argument is optional.
     */
    const val SettingsSectionArg = "section"
    const val SettingsPattern = "$Settings?$SettingsSectionArg={$SettingsSectionArg}"
    const val SectionNotifications = "notifications"

    fun settings(section: String) = "$Settings?$SettingsSectionArg=$section"
}
