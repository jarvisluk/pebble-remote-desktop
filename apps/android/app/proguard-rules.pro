# Keep source file and line numbers for readable crash reports
-keepattributes SourceFile,LineNumberTable
-renamesourcefileattribute SourceFile

# Keep kotlinx.serialization attributes, runtime, and generated serializers
-keepattributes *Annotation*, InnerClasses, RuntimeVisibleAnnotations, Signature
-dontnote kotlinx.serialization.AnnotationsKt
-keepclassmembers class kotlinx.serialization.json.** {
    *** Companion;
}
-keepclasseswithmembers class kotlinx.serialization.json.** {
    kotlinx.serialization.KSerializer serializer(...);
}
-keep,includedescriptorclasses class com.jarvislu.pebbleremotedesktop.**$$serializer { *; }
-keepclassmembers class com.jarvislu.pebbleremotedesktop.** {
    *** Companion;
}
-keepclasseswithmembers class com.jarvislu.pebbleremotedesktop.** {
    kotlinx.serialization.KSerializer serializer(...);
}

# Keep JNI native bridge methods (libpebbletunnel.so)
-keepclasseswithmembers class com.jarvislu.pebbleremotedesktop.data.PebbleTunnel {
    native <methods>;
}

# Keep WebView @JavascriptInterface bridge methods (TerminalScreen)
-keepattributes JavascriptInterface
-keepclassmembers class * {
    @android.webkit.JavascriptInterface <methods>;
}

# Silence benign warnings from OkHttp optional deps
-dontwarn okhttp3.**
-dontwarn okio.**
-dontwarn javax.annotation.**
-dontwarn org.conscrypt.**
-dontwarn org.bouncycastle.**
-dontwarn org.openjsse.**
