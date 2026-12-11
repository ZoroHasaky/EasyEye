package com.easyeye.app.ui.nav

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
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
import com.easyeye.app.BuildConfig
import com.easyeye.app.R
import com.easyeye.app.lab.LabScreen
import com.easyeye.app.server.Connection
import com.easyeye.app.server.ConnectionManager
import com.easyeye.app.ui.onboarding.AddServerScreen
import com.easyeye.app.ui.onboarding.LoginScreen
import com.easyeye.app.ui.onboarding.OnboardingViewModel
import com.easyeye.app.ui.onboarding.RegisterScreen
import com.easyeye.app.ui.onboarding.ScanScreen
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.serialization.Serializable
import javax.inject.Inject

// 页面路由（docs/05 §3.4）
@Serializable
object Splash

@Serializable
object AddServer

@Serializable
object Scan

/** 添加服务器时的登录（服务器还没有保存） */
@Serializable
object NewLogin

@Serializable
object Register

/** 已保存的服务器会话失效后重新登录 */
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
    // 添加流程（AddServer、Scan、NewLogin、Register）共用一个 ViewModel，跟随 Activity
    val onboarding: OnboardingViewModel = hiltViewModel()
    val ob by onboarding.state.collectAsStateWithLifecycle()

    // 没有服务器 → 添加服务器；没有令牌（含会话被注销）→ 登录；否则进入摄像头列表
    val root: Any =
        when {
            conn.status == Connection.Status.LOADING -> Splash
            conn.server == null -> AddServer
            !conn.loggedIn -> Login
            else -> Cameras
        }
    LaunchedEffect(root) { if (root != Splash) nav.navigateRoot(root) }
    // 核对完服务器后进入登录或注册
    LaunchedEffect(ob.proceed) {
        if (ob.proceed > 0) {
            nav.navigate(if (ob.candidate?.inviteCode != null && ob.invite != null) Register else NewLogin) {
                popUpTo(AddServer)
            }
        }
    }

    NavHost(nav, startDestination = Splash) {
        composable<Splash> { Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { CircularProgressIndicator() } }
        composable<AddServer> {
            AddServerScreen(
                state = ob,
                onAddress = onboarding::setAddress,
                onConnect = onboarding::connect,
                onScan = {
                    onboarding.clearError()
                    nav.navigate(Scan)
                },
                onConfirmFingerprint = onboarding::confirmFingerprint,
                onConfirmInsecure = onboarding::confirmInsecure,
                onLab = if (BuildConfig.DEBUG) ({ nav.navigate(Lab) }) else null,
            )
        }
        composable<Scan> {
            ScanScreen { text ->
                nav.popBackStack()
                onboarding.onScanned(text)
            }
        }
        composable<NewLogin> {
            LoginScreen(ob, conn = null, onLogin = onboarding::login, onChangeServer = { nav.popBackStack() }, onRetry = {})
        }
        composable<Register> {
            RegisterScreen(ob, onRegister = onboarding::register, onHaveAccount = {
                onboarding.skipInvite()
                nav.navigate(NewLogin) { popUpTo(AddServer) }
            })
        }
        composable<Login> {
            LoginScreen(
                ob,
                conn = conn,
                onLogin = { u, p -> if (ob.candidate != null || onboarding.useSavedServer()) onboarding.login(u, p) },
                onChangeServer = onboarding::changeServer,
                onRetry = onboarding::retryConnection,
            )
        }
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

// M3-A3 起替换为摄像头列表
@Composable
private fun Placeholder(
    title: String,
    conn: Connection,
) {
    Column(
        Modifier.fillMaxSize().padding(24.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp, Alignment.CenterVertically),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Text(title, style = MaterialTheme.typography.titleLarge)
        conn.server?.let { Text(it.name) }
        Text(conn.address ?: conn.status.name, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}
