package com.easyeye.app.ui.playback

import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import androidx.navigation.toRoute
import com.easyeye.api.apis.AuthApi
import com.easyeye.api.apis.RecordingsApi
import com.easyeye.api.models.Camera
import com.easyeye.api.models.RecordingDeleteInput
import com.easyeye.api.models.RecordingDeleteResult
import com.easyeye.api.models.User
import com.easyeye.app.cameras.CameraList
import com.easyeye.app.cameras.CameraRepository
import com.easyeye.app.net.ApiResult
import com.easyeye.app.net.call
import com.easyeye.app.playback.HomeTime
import com.easyeye.app.playback.Jumps
import com.easyeye.app.playback.Range
import com.easyeye.app.playback.RecordingFile
import com.easyeye.app.playback.RecordingSelection
import com.easyeye.app.server.ConnectionManager
import com.easyeye.app.ui.nav.Playback
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.serialization.json.Json
import java.time.LocalDate
import java.time.YearMonth
import java.time.ZoneId
import javax.inject.Inject
import com.easyeye.api.models.RecordingFile as ApiRecordingFile

/** 回放页的数据：摄像头、日期、日历和时间轴。播放本身在 [com.easyeye.app.playback.PlaybackController] 中。 */
data class PlaybackUi(
    val cameraId: Long? = null,
    /** 家庭时区。日历接口返回之前不请求时间轴、不开始播放，否则人在外地时会用错日期（docs/05 §2.4） */
    val zone: ZoneId = ZoneId.systemDefault(),
    val zoneKnown: Boolean = false,
    val date: LocalDate = LocalDate.now(),
    val month: YearMonth = YearMonth.now(),
    val calendarDays: Set<LocalDate> = emptySet(),
    val recordings: List<Range> = emptyList(),
    val motion: List<Range> = emptyList(),
    val timelineError: String? = null,
    /** 摄像头曾有移动片段；没有时“上一个 / 下一个”按录像区间跳转（docs/05 §2.4） */
    val hasMotion: Boolean = false,
    /** 打开页面或换了摄像头、日期后开始播放的时刻 */
    val startAt: Long? = null,
    /** 每次需要从 [startAt] 重新开始播放时加一 */
    val startSeq: Int = 0,
    /** 管理员可以删除录像（docs/03 §6.5） */
    val isAdmin: Boolean = false,
) {
    val dayFrom: Long get() = HomeTime.startOfDay(date, zone)
    val dayTo: Long get() = HomeTime.startOfDay(date.plusDays(1), zone)
    val today: LocalDate get() = LocalDate.now(zone)
}

/** 删除录像面板的数据（docs/05 §3.4）：这一天的录像文件和勾选的那些 */
data class DeleteUi(
    val loading: Boolean = true,
    val files: List<RecordingFile> = emptyList(),
    val selected: Set<Long> = emptySet(),
    /** 加载或删除出错时的错误码 */
    val error: String? = null,
    val busy: Boolean = false,
)

@HiltViewModel
class PlaybackViewModel
    @Inject
    constructor(
        handle: SavedStateHandle,
        private val repo: CameraRepository,
        private val api: RecordingsApi,
        private val auth: AuthApi,
        private val connection: ConnectionManager,
        private val json: Json,
    ) : ViewModel() {
        // 主页的“回放”标签没有路由参数
        private val route = runCatching { handle.toRoute<Playback>() }.getOrDefault(Playback())

        val cameras: StateFlow<CameraList> = repo.list
        val address get() = connection.state

        private val _ui = MutableStateFlow(PlaybackUi(cameraId = route.cameraId))
        val ui: StateFlow<PlaybackUi> = _ui.asStateFlow()

        private val _message = MutableStateFlow<String?>(null)

        /** 一次性提示：之前 / 之后没有移动片段 */
        val message: StateFlow<String?> = _message.asStateFlow()

        private val _delete = MutableStateFlow<DeleteUi?>(null)

        /** 删除录像面板，关着时为 null */
        val delete: StateFlow<DeleteUi?> = _delete.asStateFlow()

        private val _deleted = MutableStateFlow<RecordingDeleteResult?>(null)

        /** 一次性提示：删除了几段录像、释放了多少空间 */
        val deleted: StateFlow<RecordingDeleteResult?> = _deleted.asStateFlow()

        private var timelineJob: Job? = null
        private var refreshJob: Job? = null
        private var pendingAt: Long? = route.at

        val camera: Camera? get() =
            _ui.value.cameraId?.let { id ->
                repo.list.value.cameras
                    .firstOrNull { it.id == id }
            }

        init {
            // 从“回放”标签进入时没有指定摄像头：选第一个
            viewModelScope.launch {
                repo.list.collect { list ->
                    if (_ui.value.cameraId == null && list.cameras.isNotEmpty()) selectCamera(list.cameras.first().id, null)
                }
            }
            if (route.cameraId != null) loadCalendar(initial = true)
            viewModelScope.launch {
                runCatching { auth.getMe().body() }.getOrNull()?.let { me -> _ui.update { it.copy(isAdmin = me.role == User.Role.ADMIN) } }
            }
        }

        /** [ownList] 为 false 时是主页的标签，摄像头列表由主页维护，这里不启动也不停止 */
        fun onStart(ownList: Boolean) {
            if (ownList) repo.start(viewModelScope)
            startRefresh()
        }

        fun onStop(ownList: Boolean) {
            if (ownList) repo.stop()
            refreshJob?.cancel()
        }

        fun clearMessage() {
            _message.value = null
        }

        /** 换摄像头时保留日期和当前时刻，方便对照同一时间不同角度的画面（docs/05 §2.4） */
        fun selectCamera(
            id: Long,
            position: Long?,
        ) {
            if (id == _ui.value.cameraId && _ui.value.zoneKnown) return
            pendingAt = position
            _ui.update { it.copy(cameraId = id, hasMotion = false, recordings = emptyList(), motion = emptyList()) }
            loadCalendar(initial = !_ui.value.zoneKnown)
            if (_ui.value.zoneKnown) restart()
        }

        fun selectDay(d: LocalDate) {
            if (d == _ui.value.date) return
            pendingAt = null
            _ui.update { it.copy(date = d, month = YearMonth.from(d), recordings = emptyList(), motion = emptyList()) }
            loadCalendar(initial = false)
            restart()
        }

        fun showMonth(m: YearMonth) {
            _ui.update { it.copy(month = m) }
            loadCalendar(initial = false)
        }

        /** 播放过了 0 点：切换到第二天的时间轴，不打断播放（docs/05 §2.4） */
        fun onPosition(p: Long) {
            val u = _ui.value
            if (!u.zoneKnown || p in u.dayFrom until u.dayTo) return
            val d = HomeTime.dayOf(p, u.zone)
            _ui.update { it.copy(date = d, month = YearMonth.from(d), recordings = emptyList(), motion = emptyList()) }
            loadTimeline()
            loadCalendar(initial = false)
        }

        /**
         * 上一个 / 下一个移动片段：这一天的时间轴上没有时向服务端查询，可以跳到别的日期。
         * 返回要跳到的时刻；没有时返回 null 并显示提示。
         */
        suspend fun jump(
            position: Long?,
            forward: Boolean,
        ): Long? {
            val u = _ui.value
            val p = position ?: u.dayFrom
            val list = if (u.hasMotion) u.motion else u.recordings
            Jumps.target(list, p, forward, u.hasMotion)?.let { return it }
            val id = u.cameraId ?: return null
            if (!u.hasMotion) return null
            val dir =
                if (forward) {
                    RecordingsApi.DirectionListMotionEvents.FORWARD
                } else {
                    RecordingsApi.DirectionListMotionEvents.BACKWARD
                }
            val r = call(json) { api.listMotionEvents(id, HomeTime.iso(Jumps.searchFrom(p, forward)), dir) }
            val target = (r as? ApiResult.Ok)?.value?.firstOrNull()
            if (target == null || id != _ui.value.cameraId) {
                _message.value = if (forward) MSG_NO_NEXT else MSG_NO_PREV
                return null
            }
            val at = HomeTime.parse(target.start) - Jumps.MOTION_LEAD
            onPosition(at)
            return at
        }

        /** 打开删除录像面板：列出这一天的录像文件，默认勾上正在播放的那一段（docs/05 §3.4） */
        fun openDelete(position: Long?) {
            val u = _ui.value
            val id = u.cameraId ?: return
            if (!u.zoneKnown) return
            _delete.value = DeleteUi()
            viewModelScope.launch {
                when (val r = call(json) { api.listRecordings(id, HomeTime.iso(u.dayFrom), HomeTime.iso(u.dayTo)) }) {
                    is ApiResult.Ok -> {
                        val files = r.value.map { it.toFile() }
                        _delete.update {
                            it?.copy(
                                loading = false,
                                files = files,
                                selected = RecordingSelection.preselect(files, position),
                            )
                        }
                    }

                    is ApiResult.Err -> _delete.update { it?.copy(loading = false, error = r.error.code) }
                }
            }
        }

        fun closeDelete() {
            _delete.value = null
        }

        fun toggleDelete(fileId: Long) {
            _delete.update { d -> d?.copy(selected = RecordingSelection.toggle(d.files, d.selected, fileId)) }
        }

        fun toggleDeleteAll() {
            _delete.update { d ->
                d?.copy(selected = if (RecordingSelection.allSelected(d.files, d.selected)) emptySet() else RecordingSelection.all(d.files))
            }
        }

        /** 删除勾选的录像。成功后关掉面板，重新加载时间轴和日历；页面据 [deleted] 提示并从当前位置重新开始播放 */
        fun deleteSelected() {
            val d = _delete.value ?: return
            val id = _ui.value.cameraId ?: return
            val ids = d.files.filter { it.id in d.selected && it.deletable }.map { it.id }
            if (ids.isEmpty() || d.busy) return
            _delete.value = d.copy(busy = true, error = null)
            viewModelScope.launch {
                when (val r = call(json) { api.deleteRecordings(id, RecordingDeleteInput(ids)) }) {
                    is ApiResult.Ok -> {
                        _delete.value = null
                        _deleted.value = r.value
                        loadTimeline()
                        loadCalendar(initial = false)
                    }

                    is ApiResult.Err -> _delete.update { it?.copy(busy = false, error = r.error.code) }
                }
            }
        }

        fun clearDeleted() {
            _deleted.value = null
        }

        private fun ApiRecordingFile.toFile() =
            RecordingFile(
                id,
                HomeTime.parse(start),
                HomeTime.parse(end),
                sizeBytes,
                when (status) {
                    ApiRecordingFile.Status.COMPLETE -> RecordingFile.Status.COMPLETE
                    ApiRecordingFile.Status.RECORDING -> RecordingFile.Status.RECORDING
                    ApiRecordingFile.Status.DAMAGED -> RecordingFile.Status.DAMAGED
                },
            )

        private fun restart() {
            val u = _ui.value
            val at = pendingAt?.takeIf { it in u.dayFrom until u.dayTo } ?: u.dayFrom
            pendingAt = null
            _ui.update { it.copy(startAt = at, startSeq = it.startSeq + 1) }
            loadTimeline()
        }

        private fun loadCalendar(initial: Boolean) {
            val id = _ui.value.cameraId ?: return
            val month = _ui.value.month
            viewModelScope.launch {
                val r = call(json) { api.getCalendar(id, month.toString()) }
                if (id != _ui.value.cameraId) return@launch
                val cal = (r as? ApiResult.Ok)?.value
                val zone = HomeTime.zone(cal?.timezone)
                _ui.update { u ->
                    u.copy(
                        calendarDays = cal?.days?.mapNotNull { runCatching { LocalDate.parse(it) }.getOrNull() }?.toSet() ?: emptySet(),
                        zone = zone,
                        zoneKnown = true,
                    )
                }
                // 第一次知道家庭时区：按家里的日期确定“今天”和开始播放的时刻。
                // 从别的页面带着时刻进入时，日期取那个时刻所在的那一天
                if (initial) {
                    val d = pendingAt?.let { HomeTime.dayOf(it, zone) } ?: LocalDate.now(zone)
                    _ui.update { it.copy(date = d, month = YearMonth.from(d)) }
                    if (YearMonth.from(d) != month) loadCalendar(initial = false)
                    restart()
                }
            }
        }

        private fun loadTimeline() {
            val u = _ui.value
            val id = u.cameraId ?: return
            if (!u.zoneKnown) return
            val from = u.dayFrom
            val to = u.dayTo
            timelineJob?.cancel()
            timelineJob =
                viewModelScope.launch {
                    when (val r = call(json) { api.getTimeline(id, HomeTime.iso(from), HomeTime.iso(to)) }) {
                        is ApiResult.Ok -> {
                            if (id != _ui.value.cameraId || from != _ui.value.dayFrom) return@launch
                            val t = r.value
                            val motion = t.motionEvents.map { Range(HomeTime.parse(it.start), HomeTime.parse(it.end), it.peak) }
                            _ui.update {
                                it.copy(
                                    recordings = t.recordings.map { x -> Range(HomeTime.parse(x.start), HomeTime.parse(x.end)) },
                                    motion = motion,
                                    hasMotion = it.hasMotion || motion.isNotEmpty(),
                                    timelineError = null,
                                )
                            }
                        }

                        is ApiResult.Err -> {
                            _ui.update { it.copy(timelineError = r.error.code) }
                        }
                    }
                }
        }

        /** 今天的时间轴定时刷新（正在录像，结束时间在增长） */
        private fun startRefresh() {
            refreshJob?.cancel()
            refreshJob =
                viewModelScope.launch {
                    while (isActive) {
                        delay(TIMELINE_REFRESH_MS)
                        val u = _ui.value
                        if (u.zoneKnown && u.date == u.today) loadTimeline()
                    }
                }
        }

        companion object {
            const val MSG_NO_NEXT = "no_next_motion"
            const val MSG_NO_PREV = "no_prev_motion"
            private const val TIMELINE_REFRESH_MS = 30_000L
        }
    }
