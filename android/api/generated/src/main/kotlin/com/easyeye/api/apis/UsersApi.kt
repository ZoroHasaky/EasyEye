package com.easyeye.api.apis

import com.easyeye.api.infrastructure.CollectionFormats.*
import retrofit2.http.*
import retrofit2.Response
import okhttp3.RequestBody
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

import com.easyeye.api.models.AcceptInviteRequest
import com.easyeye.api.models.ErrorResponse
import com.easyeye.api.models.Invite
import com.easyeye.api.models.InviteCode
import com.easyeye.api.models.InviteInfo
import com.easyeye.api.models.LoginResponse
import com.easyeye.api.models.Member
import com.easyeye.api.models.PermissionList
import com.easyeye.api.models.Session
import com.easyeye.api.models.UserCreate
import com.easyeye.api.models.UserUpdate

interface UsersApi {
    /**
     * POST invites/accept
     * 接受邀请并注册
     * 用邀请码注册成员并直接登录，返回格式与 login 相同（web 写 Cookie，android 返回令牌）。只有注册成功时才消耗邀请码。 业务错误码：invite_invalid（404）、username_taken（409）、invalid_username、weak_password（400）。 
     * Responses:
     *  - 200: 已注册并登录
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param acceptInviteRequest 
     * @return [LoginResponse]
     */
    @POST("invites/accept")
    suspend fun acceptInvite(@Body acceptInviteRequest: AcceptInviteRequest): Response<LoginResponse>

    /**
     * POST invites/check
     * 查询邀请是否有效
     * 打开邀请链接时调用，不消耗邀请码（docs/04 §4.4）。无效、过期、已使用都返回 invite_invalid（404）。 邀请码放在请求体中，不出现在接口地址和日志里。 
     * Responses:
     *  - 200: 邀请有效
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param inviteCode 
     * @return [InviteInfo]
     */
    @POST("invites/check")
    suspend fun checkInvite(@Body inviteCode: InviteCode): Response<InviteInfo>

    /**
     * POST invites
     * 创建邀请（管理员）
     * 生成 128 位随机邀请码，24 小时内有效，只能用一次（docs/04 §4.4）。响应中的 code 只返回这一次。
     * Responses:
     *  - 201: 已创建
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param permissionList 
     * @return [Invite]
     */
    @POST("invites")
    suspend fun createInvite(@Body permissionList: PermissionList): Response<Invite>

    /**
     * POST users
     * 直接添加成员（管理员）
     * 不经过邀请，由管理员设置用户名和初始密码。业务错误码：username_taken（409）、invalid_username、weak_password（400）。
     * Responses:
     *  - 201: 已添加
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param userCreate 
     * @return [Member]
     */
    @POST("users")
    suspend fun createUser(@Body userCreate: UserCreate): Response<Member>

    /**
     * DELETE invites/{id}
     * 撤销未使用的邀请（管理员）
     * 
     * Responses:
     *  - 204: 已撤销
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param id 
     * @return [Unit]
     */
    @DELETE("invites/{id}")
    suspend fun deleteInvite(@Path("id") id: kotlin.Long): Response<Unit>

    /**
     * DELETE users/{id}
     * 删除成员（管理员）
     * 设备和权限一并删除。不能删除最后一个启用的管理员（last_admin，409）。
     * Responses:
     *  - 204: 已删除
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param id 
     * @return [Unit]
     */
    @DELETE("users/{id}")
    suspend fun deleteUser(@Path("id") id: kotlin.Long): Response<Unit>

    /**
     * DELETE users/{id}/sessions/{sid}
     * 注销成员的一台设备（管理员）
     * 
     * Responses:
     *  - 204: 已注销
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param id 
     * @param sid 
     * @return [Unit]
     */
    @DELETE("users/{id}/sessions/{sid}")
    suspend fun deleteUserSession(@Path("id") id: kotlin.Long, @Path("sid") sid: kotlin.Long): Response<Unit>

    /**
     * GET invites
     * 邀请列表（管理员）
     * 最近创建的在前。已使用的保留 30 天，过期未用的保留 7 天。邀请码只在创建时返回。
     * Responses:
     *  - 200: 邀请
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @return [kotlin.collections.List<Invite>]
     */
    @GET("invites")
    suspend fun listInvites(): Response<kotlin.collections.List<Invite>>

    /**
     * GET users/{id}/sessions
     * 成员的设备（管理员）
     * 
     * Responses:
     *  - 200: 未过期的会话
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param id 
     * @return [kotlin.collections.List<Session>]
     */
    @GET("users/{id}/sessions")
    suspend fun listUserSessions(@Path("id") id: kotlin.Long): Response<kotlin.collections.List<Session>>

    /**
     * GET users
     * 成员列表（管理员）
     * 
     * Responses:
     *  - 200: 管理员在前
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @return [kotlin.collections.List<Member>]
     */
    @GET("users")
    suspend fun listUsers(): Response<kotlin.collections.List<Member>>

    /**
     * PUT users/{id}/permissions
     * 设置成员的摄像头权限（管理员）
     * 整体替换。两项都为 false 的条目忽略。管理员拥有全部权限，不能设置（bad_request）。
     * Responses:
     *  - 200: 修改后的成员
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param id 
     * @param permissionList 
     * @return [Member]
     */
    @PUT("users/{id}/permissions")
    suspend fun setUserPermissions(@Path("id") id: kotlin.Long, @Body permissionList: PermissionList): Response<Member>

    /**
     * PATCH users/{id}
     * 修改成员（管理员）
     * 只修改出现的字段。重置密码、修改角色、停用时，该成员的全部设备被注销（docs/04 §4.3）。 至少保留一个启用的管理员，否则返回 last_admin（409）。改为管理员后原有的摄像头权限删除（管理员拥有全部权限）。 
     * Responses:
     *  - 200: 修改后的成员
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param id 
     * @param userUpdate 
     * @return [Member]
     */
    @PATCH("users/{id}")
    suspend fun updateUser(@Path("id") id: kotlin.Long, @Body userUpdate: UserUpdate): Response<Member>

}
