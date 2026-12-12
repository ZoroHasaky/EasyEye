# 项目专用的混淆规则。
# WebRTC 的 Java 类由 native 代码通过 JNI 按名字调用，不能改名或删除
-keep class org.webrtc.** { *; }
-keep class org.jni_zero.** { *; }
-keep class org.jni.** { *; }
-dontwarn org.webrtc.**
# JniZero 引用了 AAR 中没有打包的生成类，运行时不用到
-dontwarn org.jni_zero.**
# 生成的接口模型：查询参数的枚举按 @SerialName 转换（EnumQueryConverterFactory 用反射读取）
-keepattributes RuntimeVisibleAnnotations
-keepclassmembers enum com.easyeye.api.** { <fields>; }
