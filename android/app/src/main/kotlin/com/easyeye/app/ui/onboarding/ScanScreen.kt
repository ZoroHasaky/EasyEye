package com.easyeye.app.ui.onboarding

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.provider.Settings
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.core.CameraSelector
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.ImageProxy
import androidx.camera.core.Preview
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.easyeye.app.R
import com.easyeye.app.ui.components.FlatCard
import com.easyeye.app.ui.components.IconBadge
import com.easyeye.app.ui.components.LightSystemBarIcons
import com.easyeye.app.ui.components.OverlayIconButton
import com.easyeye.app.ui.components.PrimaryButton
import com.easyeye.app.ui.components.TopBar
import com.easyeye.app.ui.theme.LocalPalette
import com.easyeye.app.ui.theme.PlayerPalette
import com.easyeye.app.ui.theme.Radius
import com.easyeye.app.ui.theme.Space
import com.google.zxing.BarcodeFormat
import com.google.zxing.BinaryBitmap
import com.google.zxing.DecodeHintType
import com.google.zxing.MultiFormatReader
import com.google.zxing.NotFoundException
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.common.HybridBinarizer
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean

/** 扫码（docs/05 §3.1：CameraX + ZXing，不依赖 Google Play 服务）。识别到第一个二维码后回调一次。 */
@Composable
fun ScanScreen(
    onBack: () -> Unit,
    onResult: (String) -> Unit,
) {
    val context = LocalContext.current
    val palette = LocalPalette.current
    var granted by remember {
        mutableStateOf(ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED)
    }
    var denied by remember { mutableStateOf(false) }
    val launcher =
        rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {
            granted = it
            denied = !it
        }
    LaunchedEffect(Unit) { if (!granted) launcher.launch(Manifest.permission.CAMERA) }

    if (granted) {
        // 取景画面占满屏幕，上面的返回、取景框和说明用固定的深色样式
        LightSystemBarIcons()
        Box(Modifier.fillMaxSize().background(PlayerPalette.canvas)) {
            CameraPreview(onResult)
            Box(Modifier.align(Alignment.Center).size(240.dp).border(2.dp, Color.White.copy(alpha = 0.9f), RoundedCornerShape(Radius.Xl)))
            Row(
                Modifier.align(Alignment.TopStart).windowInsetsPadding(WindowInsets.safeDrawing).padding(Space.Md),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(Space.Md),
            ) {
                OverlayIconButton(R.drawable.ic_arrow_back, stringResource(R.string.back), onBack, Modifier.testTag("back"))
                Text(stringResource(R.string.scan_title), color = Color.White, fontSize = 18.sp, fontWeight = FontWeight.SemiBold)
            }
            Text(
                stringResource(R.string.scan_help),
                color = Color.White,
                fontSize = 13.sp,
                lineHeight = 18.sp,
                textAlign = TextAlign.Center,
                modifier =
                    Modifier
                        .align(Alignment.BottomCenter)
                        .windowInsetsPadding(WindowInsets.safeDrawing)
                        .padding(Space.Xxl)
                        .background(PlayerPalette.scrim, RoundedCornerShape(Radius.Md))
                        .padding(horizontal = 14.dp, vertical = 10.dp),
            )
        }
    } else {
        Column(Modifier.fillMaxSize().background(palette.canvas).windowInsetsPadding(WindowInsets.safeDrawing)) {
            TopBar(stringResource(R.string.scan_title), onBack = onBack)
            Box(Modifier.fillMaxSize().padding(Space.Lg), contentAlignment = Alignment.Center) {
                FlatCard(Modifier.widthIn(max = 420.dp).fillMaxWidth()) {
                    Column(Modifier.fillMaxWidth().padding(vertical = Space.Sm), horizontalAlignment = Alignment.CenterHorizontally) {
                        IconBadge(R.drawable.ic_qr_scan, size = 48.dp, iconSize = 24.dp)
                        Spacer(Modifier.height(Space.Md))
                        Text(
                            stringResource(if (denied) R.string.scan_permission_denied else R.string.scan_permission),
                            fontSize = 14.sp,
                            lineHeight = 20.sp,
                            color = palette.text,
                            textAlign = TextAlign.Center,
                        )
                        Spacer(Modifier.height(Space.Lg))
                        if (denied) {
                            PrimaryButton(stringResource(R.string.scan_open_settings), {
                                context.startActivity(
                                    Intent(
                                        Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                                        Uri.fromParts("package", context.packageName, null),
                                    ),
                                )
                            }, Modifier.fillMaxWidth())
                        } else {
                            PrimaryButton(
                                stringResource(R.string.scan_permission_grant),
                                { launcher.launch(Manifest.permission.CAMERA) },
                                Modifier.fillMaxWidth(),
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun CameraPreview(onResult: (String) -> Unit) {
    val context = LocalContext.current
    val owner = LocalLifecycleOwner.current
    val callback by rememberUpdatedState(onResult)
    val done = remember { AtomicBoolean(false) }
    val executor = remember { Executors.newSingleThreadExecutor() }
    val previewView = remember { PreviewView(context) }

    DisposableEffect(owner) {
        val future = ProcessCameraProvider.getInstance(context)
        future.addListener({
            val provider = future.get()
            val preview = Preview.Builder().build().also { it.surfaceProvider = previewView.surfaceProvider }
            val analysis =
                ImageAnalysis
                    .Builder()
                    .setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST)
                    .build()
                    .also {
                        it.setAnalyzer(
                            executor,
                            QrAnalyzer { text ->
                                if (done.compareAndSet(false, true)) previewView.post { callback(text) }
                            },
                        )
                    }
            provider.unbindAll()
            provider.bindToLifecycle(owner, CameraSelector.DEFAULT_BACK_CAMERA, preview, analysis)
        }, ContextCompat.getMainExecutor(context))
        onDispose {
            runCatching { future.get().unbindAll() }
            executor.shutdown()
        }
    }
    AndroidView({ previewView }, Modifier.fillMaxSize())
}

/** 只解析 Y 平面（亮度），二维码识别不需要色彩。 */
private class QrAnalyzer(
    private val onText: (String) -> Unit,
) : ImageAnalysis.Analyzer {
    private val reader =
        MultiFormatReader().apply {
            setHints(mapOf(DecodeHintType.POSSIBLE_FORMATS to listOf(BarcodeFormat.QR_CODE), DecodeHintType.TRY_HARDER to true))
        }

    override fun analyze(image: ImageProxy) {
        image.use {
            val plane = it.planes[0]
            val buf = plane.buffer
            val data = ByteArray(buf.remaining()).also(buf::get)
            val source = PlanarYUVLuminanceSource(data, plane.rowStride, it.height, 0, 0, it.width, it.height, false)
            try {
                onText(reader.decodeWithState(BinaryBitmap(HybridBinarizer(source))).text)
            } catch (_: NotFoundException) {
                // 这一帧没有二维码
            } finally {
                reader.reset()
            }
        }
    }
}
