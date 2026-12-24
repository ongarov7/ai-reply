# kotlinx.serialization keeps the generated serializers reachable through
# reflection-free lookup, but R8 still needs the companion serializer fields.
-keepattributes *Annotation*, InnerClasses
-dontnote kotlinx.serialization.**

-keepclassmembers class kz.yerek.aireply.domain.model.** {
    *** Companion;
}
-keepclasseswithmembers class kz.yerek.aireply.domain.model.** {
    kotlinx.serialization.KSerializer serializer(...);
}
-keep,includedescriptorclasses class kz.yerek.aireply.domain.model.**$$serializer { *; }

# Credential Manager finds its Google Play services provider by reflection.
-if class androidx.credentials.CredentialManager
-keep class androidx.credentials.playservices.** {
  *;
}

# The IME is instantiated by the system from the manifest entry.
-keep class kz.yerek.aireply.keyboard.ReplyKeyboardService { *; }

# A crash alert (diagnostics/CrashReporter.kt) names the exception and our own
# frame, so these keep their names and are not merged into one another: R8 had
# turned UninitializedPropertyAccessException into androidx's StartupException.
# Unused code still goes, and methods are still inlined and optimised.
-keepnames class * extends java.lang.Throwable
-keepnames class kz.yerek.aireply.**
-keepclassmembers,allowshrinking,allowoptimization class kz.yerek.aireply.** { *; }
