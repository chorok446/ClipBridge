package kr.clipbridge

import java.util.Locale

/** Korean on Korean devices, English everywhere else. */
internal fun tr(ko: String, en: String): String = if (Locale.getDefault().language == "ko") ko else en
