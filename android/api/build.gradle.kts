// 由 api/openapi.yaml 生成的接口客户端（docs/07 §4.4）。生成的代码提交到仓库，CI 重新生成后比对。
// 修改接口定义后运行 ./gradlew :api:openApiGenerate。
plugins {
    alias(libs.plugins.android.library)
    alias(libs.plugins.kotlin.serialization)
    alias(libs.plugins.openapi.generator)
}

android {
    namespace = "com.easyeye.api"
    compileSdk {
        version = release(37) { minorApiLevel = 2 }
    }

    defaultConfig {
        minSdk = 26
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

openApiGenerate {
    generatorName.set("kotlin")
    library.set("jvm-retrofit2")
    inputSpec.set(rootProject.file("../api/openapi.yaml").path)
    outputDir.set(file("generated").path)
    packageName.set("com.easyeye.api")
    generateApiTests.set(false)
    generateModelTests.set(false)
    generateApiDocumentation.set(false)
    generateModelDocumentation.set(false)
    // number 用 Double，uuid 用 String；additionalProperties 的任意值用 JsonElement，
    // 默认的 Map<String, Any> 在 kotlinx.serialization 中无法反序列化
    typeMappings.set(
        mapOf(
            "number" to "kotlin.Double",
            "UUID" to "kotlin.String",
            "AnyType" to "JsonElement",
        ),
    )
    importMappings.set(mapOf("JsonElement" to "kotlinx.serialization.json.JsonElement"))
    configOptions.set(
        mapOf(
            "serializationLibrary" to "kotlinx_serialization",
            "useCoroutines" to "true",
            "dateLibrary" to "string",
            "enumPropertyNaming" to "UPPERCASE",
            "omitGradleWrapper" to "true",
            "sourceFolder" to "src/main/kotlin",
        ),
    )
}

// 上面的类型映射之后，模型中不再有需要上下文序列化器的类型。生成器仍会给 Map 和嵌套 List 加 @Contextual，
// 运行时找不到对应的序列化器，所以去掉
tasks.named("openApiGenerate") {
    doLast {
        fileTree("generated/src/main/kotlin/com/easyeye/api/models").forEach { f ->
            f.writeText(f.readText().replace("@Contextual ", ""))
        }
    }
}

android.sourceSets["main"].kotlin.directories += "generated/src/main/kotlin"

dependencies {
    api(libs.retrofit)
    api(libs.retrofit.kotlinx.serialization)
    api(libs.kotlinx.serialization.json)
    api(libs.okhttp)
}
