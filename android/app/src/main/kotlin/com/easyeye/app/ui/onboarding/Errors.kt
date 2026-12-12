package com.easyeye.app.ui.onboarding

import androidx.annotation.StringRes
import androidx.compose.runtime.Composable
import androidx.compose.ui.res.stringResource
import com.easyeye.app.R
import com.easyeye.app.net.ApiError
import com.easyeye.app.server.OnboardingError

@StringRes
private fun messageRes(e: ApiError): Int =
    when (e.code) {
        ApiError.NETWORK -> R.string.err_network
        OnboardingError.INVALID_ADDRESS -> R.string.err_invalid_address
        OnboardingError.NOT_EASYEYE -> R.string.err_not_easyeye
        OnboardingError.SETUP_REQUIRED, "setup_required" -> R.string.err_setup_required
        OnboardingError.FINGERPRINT_MISMATCH -> R.string.err_fingerprint_mismatch
        OnboardingError.BAD_SIGNATURE -> R.string.err_bad_signature
        OnboardingError.INCOMPATIBLE -> R.string.err_incompatible
        OnboardingError.NOT_EASYEYE_QR -> R.string.err_not_easyeye_qr
        "invalid_credentials" -> R.string.err_invalid_credentials
        "invite_invalid" -> R.string.err_invite_invalid
        "username_taken" -> R.string.err_username_taken
        "invalid_username" -> R.string.err_invalid_username
        "weak_password" -> weakPasswordRes(e.details["reason"])
        "bad_request" -> R.string.err_bad_request
        "wrong_password" -> R.string.err_wrong_password
        "forbidden" -> R.string.err_forbidden
        "not_found" -> R.string.err_not_found
        "camera_offline" -> R.string.err_camera_offline
        "no_recording" -> R.string.err_no_recording
        else -> R.string.err_unknown
    }

@StringRes
private fun weakPasswordRes(reason: String?): Int =
    when (reason) {
        "too_short" -> R.string.err_weak_too_short
        "too_long" -> R.string.err_weak_too_long
        "same_as_username" -> R.string.err_weak_same_as_username
        else -> R.string.err_weak_common
    }

/** 错误文案，与 Web 的 errors 一致。 */
@Composable
fun errorText(e: ApiError): String =
    if (e.code == "rate_limited") {
        val minutes = ((e.intDetail("retryAfterSeconds") ?: 60) + 59) / 60
        stringResource(R.string.err_rate_limited, minutes)
    } else {
        stringResource(messageRes(e))
    }
