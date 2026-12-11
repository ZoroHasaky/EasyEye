package com.easyeye.player

import android.content.Context
import android.os.Handler
import android.os.Looper
import okhttp3.Call
import okhttp3.Callback
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import org.webrtc.DefaultVideoDecoderFactory
import org.webrtc.DefaultVideoEncoderFactory
import org.webrtc.EglBase
import org.webrtc.IceCandidate
import org.webrtc.MediaConstraints
import org.webrtc.MediaStreamTrack
import org.webrtc.PeerConnection
import org.webrtc.PeerConnectionFactory
import org.webrtc.RTCStatsReport
import org.webrtc.RendererCommon
import org.webrtc.RtpReceiver
import org.webrtc.RtpTransceiver
import org.webrtc.SdpObserver
import org.webrtc.SessionDescription
import org.webrtc.SurfaceViewRenderer
import org.webrtc.VideoTrack
import java.io.IOException
import java.util.concurrent.atomic.AtomicBoolean

/** 全局只创建一个 PeerConnectionFactory，使用硬件解码器（docs/05 §3.5）。 */
object Rtc {
    lateinit var egl: EglBase
        private set
    lateinit var factory: PeerConnectionFactory
        private set
    private var ready = false

    @Synchronized
    fun init(context: Context) {
        if (ready) return
        PeerConnectionFactory.initialize(
            PeerConnectionFactory.InitializationOptions.builder(context.applicationContext).createInitializationOptions(),
        )
        egl = EglBase.create()
        factory =
            PeerConnectionFactory
                .builder()
                .setVideoDecoderFactory(DefaultVideoDecoderFactory(egl.eglBaseContext))
                .setVideoEncoderFactory(DefaultVideoEncoderFactory(egl.eglBaseContext, true, true))
                .createPeerConnectionFactory()
        ready = true
    }
}

/**
 * 用 WHEP 播放一路 WebRTC 画面：只收不发（避免服务端按手机的编码能力丢掉 H.265，见 mediamtx#4059），
 * 收集 ICE 候选最多 1 秒后一次性 POST offer。
 */
class WhepPlayer(
    private val http: OkHttpClient,
    private val headers: Map<String, String>,
    private val listener: Listener,
) {
    interface Listener {
        fun onFirstFrame(
            elapsedMs: Long,
            width: Int,
            height: Int,
        )

        fun onState(state: String)

        fun onError(message: String)
    }

    private val main = Handler(Looper.getMainLooper())
    private var pc: PeerConnection? = null
    private var sessionUrl: String? = null
    private var renderer: SurfaceViewRenderer? = null
    private val posted = AtomicBoolean(false)
    private var startedAt = 0L

    fun start(
        whepUrl: String,
        view: SurfaceViewRenderer,
    ) {
        stop()
        renderer = view
        startedAt = System.nanoTime()
        posted.set(false)
        val config =
            PeerConnection.RTCConfiguration(emptyList()).apply {
                sdpSemantics = PeerConnection.SdpSemantics.UNIFIED_PLAN
                bundlePolicy = PeerConnection.BundlePolicy.MAXBUNDLE
            }
        val conn =
            Rtc.factory.createPeerConnection(
                config,
                object : PeerConnection.Observer {
                    override fun onIceGatheringChange(state: PeerConnection.IceGatheringState) {
                        if (state == PeerConnection.IceGatheringState.COMPLETE) postOffer(whepUrl)
                    }

                    override fun onConnectionChange(state: PeerConnection.PeerConnectionState) {
                        main.post { listener.onState(state.name.lowercase()) }
                    }

                    override fun onTrack(transceiver: RtpTransceiver) {
                        val track = transceiver.receiver.track()
                        if (track is VideoTrack) main.post { renderer?.let { track.addSink(it) } }
                    }

                    override fun onAddTrack(
                        receiver: RtpReceiver,
                        streams: Array<out org.webrtc.MediaStream>,
                    ) {}

                    override fun onSignalingChange(state: PeerConnection.SignalingState) {}

                    override fun onIceConnectionChange(state: PeerConnection.IceConnectionState) {}

                    override fun onIceConnectionReceivingChange(receiving: Boolean) {}

                    override fun onIceCandidate(candidate: IceCandidate) {}

                    override fun onIceCandidatesRemoved(candidates: Array<out IceCandidate>) {}

                    override fun onAddStream(stream: org.webrtc.MediaStream) {}

                    override fun onRemoveStream(stream: org.webrtc.MediaStream) {}

                    override fun onDataChannel(channel: org.webrtc.DataChannel) {}

                    override fun onRenegotiationNeeded() {}
                },
            ) ?: return listener.onError("createPeerConnection failed")
        pc = conn
        val recvOnly = RtpTransceiver.RtpTransceiverInit(RtpTransceiver.RtpTransceiverDirection.RECV_ONLY)
        conn.addTransceiver(MediaStreamTrack.MediaType.MEDIA_TYPE_VIDEO, recvOnly)
        conn.addTransceiver(MediaStreamTrack.MediaType.MEDIA_TYPE_AUDIO, recvOnly)

        view.init(
            Rtc.egl.eglBaseContext,
            object : RendererCommon.RendererEvents {
                override fun onFirstFrameRendered() {
                    val ms = (System.nanoTime() - startedAt) / 1_000_000
                    main.post { listener.onFirstFrame(ms, lastWidth, lastHeight) }
                }

                override fun onFrameResolutionChanged(
                    width: Int,
                    height: Int,
                    rotation: Int,
                ) {
                    lastWidth = width
                    lastHeight = height
                }
            },
        )
        conn.createOffer(
            object : SimpleSdp() {
                override fun onCreateSuccess(desc: SessionDescription) {
                    conn.setLocalDescription(SimpleSdp(), desc)
                    main.postDelayed({ postOffer(whepUrl) }, 1000) // 最多等 1 秒
                }

                override fun onCreateFailure(error: String) = listener.onError("createOffer: $error")
            },
            MediaConstraints(),
        )
    }

    private var lastWidth = 0
    private var lastHeight = 0

    private fun postOffer(whepUrl: String) {
        val conn = pc ?: return
        if (!posted.compareAndSet(false, true)) return
        val offer = conn.localDescription?.description ?: return listener.onError("no local description")
        val req =
            Request
                .Builder()
                .url(whepUrl)
                .apply { headers.forEach { (k, v) -> header(k, v) } }
                .post(offer.toRequestBody("application/sdp".toMediaType()))
                .build()
        http.newCall(req).enqueue(
            object : Callback {
                override fun onFailure(
                    call: Call,
                    e: IOException,
                ) = main.post { listener.onError("WHEP: ${e.message}") }.let { }

                override fun onResponse(
                    call: Call,
                    response: Response,
                ) {
                    response.use {
                        if (it.code != 201) return main.post { listener.onError("WHEP HTTP ${it.code}") }.let { }
                        sessionUrl =
                            it.header("Location")?.let { loc ->
                                it.request.url
                                    .resolve(loc)
                                    ?.toString()
                            }
                        val answer = it.body.string()
                        conn.setRemoteDescription(
                            object : SimpleSdp() {
                                override fun onSetFailure(error: String) = listener.onError("setRemoteDescription: $error")
                            },
                            SessionDescription(SessionDescription.Type.ANSWER, answer),
                        )
                    }
                }
            },
        )
    }

    /** 读取视频的编码、帧率和 ICE 连接方式。 */
    fun stats(callback: (String) -> Unit) {
        val conn = pc ?: return callback("")
        conn.getStats { report: RTCStatsReport ->
            val m = report.statsMap
            var codec = ""
            var fps = ""
            var decoder = ""
            var pair = ""
            m.values.forEach { s ->
                if (s.type == "inbound-rtp" && s.members["kind"] == "video") {
                    codec = (m[s.members["codecId"]]?.members?.get("mimeType") ?: "").toString()
                    fps = (s.members["framesPerSecond"] ?: "").toString()
                    decoder = (s.members["decoderImplementation"] ?: "").toString()
                }
                if (s.type == "candidate-pair" && s.members["nominated"] == true && s.members["state"] == "succeeded") {
                    val local = m[s.members["localCandidateId"]]?.members
                    pair = "${local?.get("candidateType")}/${local?.get("protocol")}"
                }
            }
            main.post { callback("$codec ${fps}fps decoder=$decoder ice=$pair") }
        }
    }

    fun stop() {
        sessionUrl?.let { url ->
            val req =
                Request
                    .Builder()
                    .url(url)
                    .apply { headers.forEach { (k, v) -> header(k, v) } }
                    .delete()
                    .build()
            http.newCall(req).enqueue(
                object : Callback {
                    override fun onFailure(
                        call: Call,
                        e: IOException,
                    ) {}

                    override fun onResponse(
                        call: Call,
                        response: Response,
                    ) = response.close()
                },
            )
        }
        sessionUrl = null
        pc?.dispose()
        pc = null
        renderer?.release()
        renderer = null
    }
}

private open class SimpleSdp : SdpObserver {
    override fun onCreateSuccess(desc: SessionDescription) {}

    override fun onSetSuccess() {}

    override fun onCreateFailure(error: String) {}

    override fun onSetFailure(error: String) {}
}
