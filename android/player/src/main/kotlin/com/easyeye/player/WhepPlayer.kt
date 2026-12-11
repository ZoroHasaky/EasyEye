package com.easyeye.player

import android.content.Context
import android.graphics.Bitmap
import android.os.Handler
import android.os.Looper
import okhttp3.Call
import okhttp3.Callback
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import org.webrtc.AudioTrack
import org.webrtc.DefaultVideoDecoderFactory
import org.webrtc.EglBase
import org.webrtc.IceCandidate
import org.webrtc.MediaConstraints
import org.webrtc.MediaStreamTrack
import org.webrtc.PeerConnection
import org.webrtc.PeerConnectionFactory
import org.webrtc.RendererCommon
import org.webrtc.RtpReceiver
import org.webrtc.RtpTransceiver
import org.webrtc.SdpObserver
import org.webrtc.SessionDescription
import org.webrtc.SurfaceViewRenderer
import org.webrtc.VideoTrack
import org.webrtc.audio.JavaAudioDeviceModule
import java.io.IOException
import java.util.concurrent.atomic.AtomicBoolean

/** 全局只创建一个 PeerConnectionFactory，使用硬件解码器（docs/05 §3.5）。 */
object Rtc {
    lateinit var egl: EglBase
        private set
    lateinit var factory: PeerConnectionFactory
        private set
    private var ready = false

    /** 创建失败（设备缺少 libwebrtc 需要的能力等）时返回 false，调用方改用 LL-HLS。 */
    @Synchronized
    fun init(context: Context): Boolean {
        if (ready) return true
        return runCatching {
            PeerConnectionFactory.initialize(
                PeerConnectionFactory.InitializationOptions.builder(context.applicationContext).createInitializationOptions(),
            )
            egl = EglBase.create()
            // 只收不发：不打开麦克风，App 不需要录音权限
            val adm =
                JavaAudioDeviceModule
                    .builder(context.applicationContext)
                    .setUseHardwareAcousticEchoCanceler(false)
                    .setUseHardwareNoiseSuppressor(false)
                    .createAudioDeviceModule()
            factory =
                PeerConnectionFactory
                    .builder()
                    .setAudioDeviceModule(adm)
                    .setVideoDecoderFactory(DefaultVideoDecoderFactory(egl.eglBaseContext))
                    .createPeerConnectionFactory()
            ready = true
        }.isSuccess
    }
}

/** WHEP 请求的结果。 */
sealed interface WhepError {
    /** 接口返回了错误，[code] 是 error.code（例如 camera_offline） */
    data class Http(
        val status: Int,
        val code: String,
    ) : WhepError

    /** 网络错误、SDP 协商失败等 */
    data class Other(
        val message: String,
    ) : WhepError
}

/**
 * 用 WHEP 播放一路 WebRTC 画面：只收不发（避免服务端按手机的编码能力丢掉 H.265，见 mediamtx#4059），
 * 收集 ICE 候选最多 1 秒后一次性 POST offer（docs/05 §3.5）。
 *
 * [http] 是 App 访问服务器用的客户端：请求地址可以是接口的占位地址，由它换成当前地址并带上令牌。
 * 所有回调都在主线程。
 */
class WhepPlayer(
    private val http: OkHttpClient,
    private val listener: Listener,
) {
    interface Listener {
        fun onFirstFrame()

        /** 连接中断（ICE failed / disconnected 持续 3 秒） */
        fun onDisconnected()

        fun onError(error: WhepError)
    }

    private val main = Handler(Looper.getMainLooper())
    private var pc: PeerConnection? = null
    private var sessionUrl: String? = null
    private var renderer: SurfaceViewRenderer? = null
    private var audio: AudioTrack? = null
    private var muted = true
    private val posted = AtomicBoolean(false)

    /** 每次 start / stop 加一，旧连接的回调据此忽略 */
    private var gen = 0

    fun start(
        whepUrl: String,
        view: SurfaceViewRenderer,
    ) {
        stop()
        val g = ++gen
        renderer = view
        posted.set(false)
        val config =
            PeerConnection.RTCConfiguration(emptyList()).apply {
                sdpSemantics = PeerConnection.SdpSemantics.UNIFIED_PLAN
                bundlePolicy = PeerConnection.BundlePolicy.MAXBUNDLE
            }
        val conn =
            Rtc.factory.createPeerConnection(config, observer(g, whepUrl))
                ?: return listener.onError(WhepError.Other("createPeerConnection failed"))
        pc = conn
        val recvOnly = RtpTransceiver.RtpTransceiverInit(RtpTransceiver.RtpTransceiverDirection.RECV_ONLY)
        conn.addTransceiver(MediaStreamTrack.MediaType.MEDIA_TYPE_VIDEO, recvOnly)
        conn.addTransceiver(MediaStreamTrack.MediaType.MEDIA_TYPE_AUDIO, recvOnly)

        view.init(
            Rtc.egl.eglBaseContext,
            object : RendererCommon.RendererEvents {
                override fun onFirstFrameRendered() {
                    main.post { if (g == gen) listener.onFirstFrame() }
                }

                override fun onFrameResolutionChanged(
                    width: Int,
                    height: Int,
                    rotation: Int,
                ) = Unit
            },
        )
        view.setScalingType(RendererCommon.ScalingType.SCALE_ASPECT_FIT)
        conn.createOffer(
            object : SimpleSdp() {
                override fun onCreateSuccess(desc: SessionDescription) {
                    conn.setLocalDescription(SimpleSdp(), desc)
                    main.postDelayed({ if (g == gen) postOffer(g, whepUrl) }, 1000) // 最多等 1 秒
                }

                override fun onCreateFailure(error: String) {
                    main.post { if (g == gen) listener.onError(WhepError.Other("createOffer: $error")) }
                }
            },
            MediaConstraints(),
        )
    }

    private fun observer(
        g: Int,
        whepUrl: String,
    ) = object : PeerConnection.Observer {
        override fun onIceGatheringChange(state: PeerConnection.IceGatheringState) {
            if (state == PeerConnection.IceGatheringState.COMPLETE) main.post { if (g == gen) postOffer(g, whepUrl) }
        }

        override fun onConnectionChange(state: PeerConnection.PeerConnectionState) {
            main.post {
                if (g != gen) return@post
                when (state) {
                    PeerConnection.PeerConnectionState.FAILED -> {
                        listener.onDisconnected()
                    }

                    // disconnected 可能自行恢复，等 3 秒再判断
                    PeerConnection.PeerConnectionState.DISCONNECTED -> {
                        main.postDelayed({
                            if (g == gen && pc?.connectionState() != PeerConnection.PeerConnectionState.CONNECTED) {
                                listener.onDisconnected()
                            }
                        }, 3_000)
                    }

                    else -> {
                        Unit
                    }
                }
            }
        }

        override fun onTrack(transceiver: RtpTransceiver) {
            val track = transceiver.receiver.track()
            main.post {
                if (g != gen) return@post
                when (track) {
                    is VideoTrack -> {
                        renderer?.let { track.addSink(it) }
                    }

                    is AudioTrack -> {
                        audio = track
                        track.setEnabled(!muted)
                    }
                }
            }
        }

        override fun onAddTrack(
            receiver: RtpReceiver,
            streams: Array<out org.webrtc.MediaStream>,
        ) = Unit

        override fun onSignalingChange(state: PeerConnection.SignalingState) = Unit

        override fun onIceConnectionChange(state: PeerConnection.IceConnectionState) = Unit

        override fun onIceConnectionReceivingChange(receiving: Boolean) = Unit

        override fun onIceCandidate(candidate: IceCandidate) = Unit

        override fun onIceCandidatesRemoved(candidates: Array<out IceCandidate>) = Unit

        override fun onAddStream(stream: org.webrtc.MediaStream) = Unit

        override fun onRemoveStream(stream: org.webrtc.MediaStream) = Unit

        override fun onDataChannel(channel: org.webrtc.DataChannel) = Unit

        override fun onRenegotiationNeeded() = Unit
    }

    private fun postOffer(
        g: Int,
        whepUrl: String,
    ) {
        val conn = pc ?: return
        if (!posted.compareAndSet(false, true)) return
        val offer = conn.localDescription?.description ?: return listener.onError(WhepError.Other("no local description"))
        val req =
            Request
                .Builder()
                .url(whepUrl)
                .post(offer.toRequestBody("application/sdp".toMediaType()))
                .build()
        http.newCall(req).enqueue(
            object : Callback {
                override fun onFailure(
                    call: Call,
                    e: IOException,
                ) {
                    // 网络错误：与 WebRTC 本身无关，按普通的连接失败重试，不改用 LL-HLS
                    main.post { if (g == gen) listener.onError(WhepError.Http(0, "network")) }
                }

                override fun onResponse(
                    call: Call,
                    response: Response,
                ) {
                    response.use {
                        val body = it.body.string()
                        if (it.code != 201) {
                            val code =
                                Regex("\"code\"\\s*:\\s*\"([^\"]+)\"")
                                    .find(body)
                                    ?.groupValues
                                    ?.get(1)
                                    .orEmpty()
                            main.post { if (g == gen) listener.onError(WhepError.Http(it.code, code)) }
                            return
                        }
                        val location =
                            it.header("Location")?.let { loc ->
                                it.request.url
                                    .resolve(loc)
                                    ?.toString()
                            }
                        main.post {
                            if (g != gen) {
                                // 已经停止：会话交给 stop 的逻辑删除
                                location?.let(::deleteSession)
                                return@post
                            }
                            sessionUrl = location
                            conn.setRemoteDescription(
                                object : SimpleSdp() {
                                    override fun onSetFailure(error: String) {
                                        main.post { if (g == gen) listener.onError(WhepError.Other("setRemoteDescription: $error")) }
                                    }
                                },
                                SessionDescription(SessionDescription.Type.ANSWER, body),
                            )
                        }
                    }
                }
            },
        )
    }

    fun setMuted(value: Boolean) {
        muted = value
        audio?.setEnabled(!value)
    }

    /** 截图：取下一帧（docs/05 §3.5）。 */
    fun snapshot(callback: (Bitmap?) -> Unit) {
        val view = renderer ?: return callback(null)
        view.addFrameListener({ bmp -> main.post { callback(bmp) } }, 1f)
    }

    /** 停止播放，并在后台删除服务端的 WHEP 会话。 */
    fun stop() {
        gen++
        sessionUrl?.let(::deleteSession)
        sessionUrl = null
        audio = null
        pc?.dispose()
        pc = null
        renderer?.release()
        renderer = null
    }

    private fun deleteSession(url: String) {
        http
            .newCall(
                Request
                    .Builder()
                    .url(url)
                    .delete()
                    .build(),
            ).enqueue(
                object : Callback {
                    override fun onFailure(
                        call: Call,
                        e: IOException,
                    ) = Unit

                    override fun onResponse(
                        call: Call,
                        response: Response,
                    ) = response.close()
                },
            )
    }
}

private open class SimpleSdp : SdpObserver {
    override fun onCreateSuccess(desc: SessionDescription) = Unit

    override fun onSetSuccess() = Unit

    override fun onCreateFailure(error: String) = Unit

    override fun onSetFailure(error: String) = Unit
}
