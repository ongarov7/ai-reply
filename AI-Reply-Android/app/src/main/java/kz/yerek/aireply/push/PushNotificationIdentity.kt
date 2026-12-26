package kz.yerek.aireply.push

/** PendingIntent equality includes this URI, so even colliding Java hash codes stay distinct. */
object PushNotificationIdentity {
    fun tapUri(notificationId: String, deliveryId: String?): String =
        "aireply-push://notification/$notificationId/${deliveryId.orEmpty()}"
}
