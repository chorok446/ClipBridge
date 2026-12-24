package kr.clipbridge

internal object Versions {
    private fun parse(s: String): List<Int>? {
        val parts = s.removePrefix("v").split(".")
        if (parts.size != 3) return null
        val numbers = parts.mapNotNull { p -> p.takeIf { it.isNotEmpty() && it.all { c -> c in '0'..'9' } }?.toIntOrNull() }
        return numbers.takeIf { it.size == 3 }
    }

    fun newer(candidate: String, current: String): Boolean {
        val a = parse(candidate) ?: return false
        val b = parse(current) ?: return false
        for (i in 0..2) if (a[i] != b[i]) return a[i] > b[i]
        return false
    }
}
