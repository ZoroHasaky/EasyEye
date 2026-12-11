package com.easyeye.app.ui.nav

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation.NavHostController
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController
import com.easyeye.app.R
import com.easyeye.app.lab.LabScreen
import com.easyeye.app.server.Connection
import com.easyeye.app.server.ConnectionManager
import com.easyeye.app.server.ServerIdentity
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.serialization.Serializable
import javax.inject.Inject

// 页面路由（docs/05 §3.4）。各页面在 M3-A2 起逐个替换占位内容。
@Serializable
object Splash

@Serializable
object AddServer

@Serializable
object Login

@Serializable
object Cameras

@Serializable
object Lab

@HiltViewModel
class AppViewModel
    @Inject
    constructor(
        connection: ConnectionManager,
    ) : ViewModel() {
        val connection = connection.state
    }

@Composable
fun AppNav(vm: AppViewModel = hiltViewModel()) {
    val nav = rememberNavController()
    val conn by vm.connection.collectAsStateWithLifecycle()
    // 没有服务器 → 添加服务器；没有令牌（含会话被注销）→ 登录；否则进入摄像头列表
    val target: Any =
        when {
            conn.status == Connection.Status.LOADING -> Splash
            conn.server == null -> AddServer
            !conn.loggedIn -> Login
            else -> Cameras
        }
    LaunchedEffect(target) { if (target != Splash) nav.navigateRoot(target) }
    NavHost(nav, startDestination = Splash) {
        composable<Splash> { Centered { CircularProgressIndicator() } }
        composable<AddServer> { Placeholder(stringResource(R.string.welcome_subtitle), conn, onLab = { nav.navigate(Lab) }) }
        composable<Login> { Placeholder(stringResource(R.string.login_title), conn) }
        composable<Cameras> { Placeholder(stringResource(R.string.cameras_title), conn) }
        composable<Lab> { LabScreen() }
    }
}

private fun NavHostController.navigateRoot(route: Any) {
    navigate(route) {
        popUpTo(graph.id) { inclusive = true }
        launchSingleTop = true
    }
}

@Composable
private fun Centered(content: @Composable () -> Unit) {
    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { content() }
}

@Composable
private fun Placeholder(
    title: String,
    conn: Connection,
    onLab: (() -> Unit)? = null,
) {
    Column(
        Modifier.fillMaxSize().padding(24.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp, Alignment.CenterVertically),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Text(title, style = MaterialTheme.typography.titleLarge)
        conn.server?.let {
            Text(it.name)
            Text(ServerIdentity.displayFingerprint(ServerIdentity.fingerprint(it.publicKey)))
        }
        Text(conn.address ?: conn.status.name, color = MaterialTheme.colorScheme.onSurfaceVariant)
        if (onLab != null) {
            TextButton(onClick = onLab) { Text(stringResource(R.string.lab_entry)) }
        }
    }
}
