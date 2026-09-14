# kotlinx.serialization: the generated serializers are reached by name, so R8
# must keep them and the Companion objects the plugin hangs them on. These are
# the rules the library documents; nothing else in the app is reached by
# reflection (OkHttp and Coil ship their own consumer rules).
-keepattributes *Annotation*, InnerClasses
-dontnote kotlinx.serialization.**
-keepclassmembers class kotlinx.serialization.json.** { *** Companion; }
-keepclasseswithmembers class kotlinx.serialization.json.** { kotlinx.serialization.KSerializer serializer(...); }
-keep,includedescriptorclasses class tj.hayat.beauty.**$$serializer { *; }
-keepclassmembers class tj.hayat.beauty.** { *** Companion; }
-keepclasseswithmembers class tj.hayat.beauty.** { kotlinx.serialization.KSerializer serializer(...); }
# The models themselves: their field names are the JSON keys.
-keep @kotlinx.serialization.Serializable class tj.hayat.beauty.** { *; }
