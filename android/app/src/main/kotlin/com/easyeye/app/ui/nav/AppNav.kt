package com.easyeye.app.ui.nav

import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.FiniteAnimationSpec
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation.NavHostController
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController
import androidx.navigation.toRoute
import com.easyeye.app.server.Connection
import com.easyeye.app.server.ConnectionManager
import com.easyeye.app.server.ServerDiscovery
import com.easyeye.app.ui.cameras.HomeScreen
import com.easyeye.app.ui.live.LiveScreen
import com.easyeye.app.ui.me.MeDetailScreen
import com.easyeye.app.ui.me.MePage
import com.easyeye.app.ui.onboarding.AddServerScreen
import com.easyeye.app.ui.onboarding.LoginScreen
import com.easyeye.app.ui.onboarding.OnboardingViewModel
import com.easyeye.app.ui.onboarding.RegisterScreen
import com.easyeye.app.ui.onboarding.ScanScreen
import com.easyeye.app.ui.playback.PlaybackScreen
import com.easyeye.app.ui.theme.LocalPalette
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

/** 实时预览 */
@Serializable
data class Live(
    val cameraId: Long,
)

/** 录像回放。[cameraId] 为 null 时选第一个摄像头；[at] 是开始播放的时刻（毫秒），为 null 时从这一天开始 */
@Serializable
data class Playback(
    val cameraId: Long? = null,
    val at: Long? = null,
)

/** “我的”里的二级页，[page] 是 [MePage] 的名称。平板上二级页显示在右栏，不经过路由 */
@Serializable
data class MeDetail(
    val page: String,
)

@HiltViewModel
class AppViewModel
    @Inject
    constructor(
        connection: ConnectionManager,
    ) : ViewModel() {
        val connection = connection.state
    }

/** 页面切换：新页面从右侧滑入并淡入，返回时反向 */
private object NavMotion {
    const val MILLIS = 280

    val slide: FiniteAnimationSpec<IntOffset> = tween(MILLIS, easing = CubicBezierEasing(0.2f, 0f, 0f, 1f))
    val enterFade = fadeIn(tween(MILLIS))
    val exitFade = fadeOut(tween(MILLIS / 2))

    /** 滑动的距离：页面宽度的六分之一 */
    fun distance(width: Int) = width / 6
}

@Composable
fun AppNav(vm: AppViewModel = hiltViewModel()) {
    val nav = rememberNavController()
    // 不随生命周期停止收集：锁定时（指纹解锁）页面的生命周期停在 CREATED，根页面仍要跟着切换，解锁后直接就是对应的页面
    val conn by vm.connection.collectAsState()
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

    NavHost(
        nav,
        startDestination = Splash,
        enterTransition = { slideInHorizontally(NavMotion.slide) { NavMotion.distance(it) } + NavMotion.enterFade },
        exitTransition = { NavMotion.exitFade },
        popEnterTransition = { slideInHorizontally(NavMotion.slide) { -NavMotion.distance(it) } + NavMotion.enterFade },
        popExitTransition = { slideOutHorizontally(NavMotion.slide) { NavMotion.distance(it) } + NavMotion.exitFade },
    ) {
        composable<Splash> {
            Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                CircularProgressIndicator(Modifier.size(28.dp), color = LocalPalette.current.primary, strokeWidth = 2.5.dp)
            }
        }
        composable<AddServer> {
            // 只在页面可见时搜索局域网中的服务器
            val context = LocalContext.current
            val discovery = remember { ServerDiscovery(context.applicationContext) }
            val found by remember { discovery.servers() }.collectAsStateWithLifecycle(emptyList())
            AddServerScreen(
                state = ob,
                found = found,
                onFound = onboarding::connectFound,
                onAddress = onboarding::setAddress,
                onConnect = onboarding::connect,
                onScan = {
                    onboarding.clearError()
                    nav.navigate(Scan)
                },
                onConfirmFingerprint = onboarding::confirmFingerprint,
                onConfirmInsecure = onboarding::confirmInsecure,
            )
        }
        composable<Scan> {
            ScanScreen(onBack = { nav.popBackStack() }) { text ->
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
        composable<Cameras> {
            HomeScreen(
                onOpenCamera = { nav.navigate(Live(it)) },
                onPlayback = { nav.navigate(Playback(it)) },
                onOpenMePage = { nav.navigate(MeDetail(it.name)) },
            )
        }
        composable<Playback> { PlaybackScreen(onBack = { nav.popBackStack() }) }
        composable<Live> { entry ->
            LiveScreen(
                cameraId = entry.toRoute<Live>().cameraId,
                onBack = { nav.popBackStack() },
                // 切换摄像头：替换当前页，返回时回到列表
                onSwitch = { id -> nav.navigate(Live(id)) { popUpTo<Live> { inclusive = true } } },
                onPlayback = { id -> nav.navigate(Playback(id)) },
            )
        }
        composable<MeDetail> { entry ->
            MeDetailScreen(page = MePage.of(entry.toRoute<MeDetail>().page), onBack = { nav.popBackStack() })
        }
    }
}

private fun NavHostController.navigateRoot(route: Any) {
    navigate(route) {
        popUpTo(graph.id) { inclusive = true }
        launchSingleTop = true
    }
}
