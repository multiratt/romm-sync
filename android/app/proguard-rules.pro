-keep class rommcore.** { *; }
-keep class go.** { *; }

# Keep kotlinx.serialization DTOs, serializers, and companion objects
-keepattributes *Annotation*, InnerClasses, Signature, EnclosingMethod
-keepclassmembers class kotlinx.serialization.json.** { *; }
-keep class com.rommsync.app.data.** { *; }
-keep class com.rommsync.app.platform.AndroidInputProfile** { *; }
-keep class com.rommsync.app.platform.ConnectedController** { *; }
-keepclassmembers class **$$serializer { *; }
-if @kotlinx.serialization.Serializable class **
-keepclassmembers class <1> {
    static <1>$Companion Companion;
}
-if @kotlinx.serialization.Serializable class **
-keepclassmembers class <1>$Companion {
    kotlinx.serialization.KSerializer serializer(...);
}

# Keep CameraX / ZXing / Coil runtime classes
-dontwarn java.lang.instrument.**
-dontwarn sun.misc.Unsafe
-dontwarn org.slf4j.**
-dontwarn javax.annotation.**
