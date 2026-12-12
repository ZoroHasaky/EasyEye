package com.easyeye.app.ui.me

/** “我的”里的二级页 */
enum class MePage {
    /** 服务器信息和地址管理 */
    SERVER,

    /** 我的设备：登录过的会话 */
    SESSIONS,

    /** 通用设置：外观主题 */
    GENERAL,

    /** 版本与更新、崩溃日志 */
    ABOUT,
    ;

    companion object {
        fun of(name: String): MePage = entries.firstOrNull { it.name == name } ?: SERVER
    }
}
