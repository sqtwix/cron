package com.example.cron_android_client.data

import android.content.Context
import com.example.cron_android_client.BuildConfig
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import okhttp3.Call
import okhttp3.Callback
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.util.concurrent.TimeUnit
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

class ApiException(val status: Int, message: String) : IOException(message)

class BusApi private constructor(context: Context) {
    private val store = AccountStore(context, BuildConfig.BACKEND_URL)
    private val accountMutex = Mutex()
    private var accountToken: String? = null
    private val http = OkHttpClient.Builder()
        .connectTimeout(5, TimeUnit.SECONDS)
        .callTimeout(15, TimeUnit.SECONDS)
        .retryOnConnectionFailure(false)
        .followRedirects(false)
        .followSslRedirects(false)
        .build()

    suspend fun ensureAccount(): String = accountMutex.withLock {
        accountToken?.let { return@withLock it }
        withContext(Dispatchers.IO) { store.read() }?.let {
            accountToken = it
            return@withLock it
        }
        val token = JSONObject(request("POST", listOf("auth", "anonymous"), JSONObject(), auth = null))
            .getString("token")
        withContext(Dispatchers.IO) { store.save(token) }
        accountToken = token
        token
    }

    suspend fun patterns(): List<Pattern> =
        JSONArray(authorized("GET", listOf("patterns"))).objects().map { it.toPattern() }

    suspend fun save(draft: PatternDraft, id: Long?): Pattern {
        val body = JSONObject()
            .put("name", draft.name.trim())
            .put("stop_id", requireNotNull(draft.stop).id)
            .put("route_ids", JSONArray(draft.routes.map { it.id }))
            .put("intervals", JSONArray(draft.intervals.map {
                JSONObject().put("start", it.start).put("end", it.end)
            }))
            .put("days_of_week", JSONArray(draft.days.sorted()))
            .put("notify_before_min", draft.lead.toInt())
            .put("active", draft.active)
        val path = if (id == null) listOf("patterns") else listOf("patterns", id.toString())
        return JSONObject(authorized(if (id == null) "POST" else "PUT", path, body)).toPattern()
    }

    suspend fun setActive(id: Long, active: Boolean): Pattern =
        JSONObject(authorized("PATCH", listOf("patterns", id.toString()), JSONObject().put("active", active)))
            .toPattern()

    suspend fun delete(id: Long) {
        authorized("DELETE", listOf("patterns", id.toString()))
    }

    suspend fun routes(stopId: String?, query: String, offset: Int): DirectoryPage {
        val path = if (stopId == null) listOf("routes") else listOf("stops", stopId, "routes")
        return directory(path, query, offset) {
            DirectoryItem(
                it.getString("route_id"),
                it.getString("short_name").ifBlank { it.getString("long_name") },
                it.optString("long_name")
            )
        }
    }

    suspend fun stops(routeIds: List<String>, query: String, offset: Int): DirectoryPage =
        directory(listOf("stops"), query, offset, routeIds.map { "route_id" to it }) {
            DirectoryItem(
                it.getString("stop_id"), it.getString("name"),
                "%.5f, %.5f".format(java.util.Locale.ROOT, it.getDouble("lat"), it.getDouble("lon"))
            )
        }

    suspend fun registerFCM(token: String) {
        authorized("PUT", listOf("me", "fcm-token"), JSONObject().put("fcm_token", token))
    }

    // A push callback can arrive before the user has opened the app.
    suspend fun registerRefreshedFCM(token: String) {
        val existing = accountMutex.withLock {
            accountToken ?: withContext(Dispatchers.IO) { store.read() }
        } ?: return
        request("PUT", listOf("me", "fcm-token"), JSONObject().put("fcm_token", token), auth = existing)
    }

    private suspend fun directory(
        path: List<String>,
        query: String,
        offset: Int,
        extra: List<Pair<String, String>> = emptyList(),
        item: (JSONObject) -> DirectoryItem
    ): DirectoryPage {
        val params = listOf("q" to query, "limit" to "30", "offset" to offset.toString()) + extra
        val result = JSONObject(authorized("GET", path, params = params))
        return DirectoryPage(
            result.getJSONArray("items").objects().map(item),
            if (result.isNull("next_offset")) null else result.getInt("next_offset")
        )
    }

    private suspend fun authorized(
        method: String,
        path: List<String>,
        body: JSONObject? = null,
        params: List<Pair<String, String>> = emptyList()
    ): String = request(method, path, body, params, ensureAccount())

    private suspend fun request(
        method: String,
        path: List<String>,
        body: JSONObject? = null,
        params: List<Pair<String, String>> = emptyList(),
        auth: String?
    ): String {
        val base = BuildConfig.BACKEND_URL.toHttpUrlOrNull()
            ?: throw IOException("Configure the backend URL before using the app.")
        if (!BuildConfig.DEBUG && !base.isHttps) throw IOException("The backend URL must use HTTPS.")
        val url = base.newBuilder().apply {
            path.forEach { addPathSegment(it) }
            params.forEach { (key, value) -> addQueryParameter(key, value) }
        }.build()
        val request = Request.Builder().url(url).header("Accept", "application/json").apply {
            auth?.let { header("Authorization", "Bearer $it") }
            method(method, body?.toString()?.toRequestBody("application/json".toMediaType()))
        }.build()
        return suspendCancellableCoroutine { continuation ->
            val call = http.newCall(request)
            continuation.invokeOnCancellation { call.cancel() }
            call.enqueue(object : Callback {
                override fun onFailure(call: Call, e: IOException) {
                    continuation.resumeWithException(IOException("Could not connect to the backend.", e))
                }

                override fun onResponse(call: Call, response: Response) {
                    val result = runCatching {
                        response.use {
                            val text = it.body?.string().orEmpty()
                            if (!it.isSuccessful) {
                                val message = runCatching {
                                    JSONObject(text).getJSONObject("error").getString("message")
                                }.getOrDefault("Request failed (" + it.code + ").")
                                throw ApiException(it.code, message)
                            }
                            text
                        }
                    }
                    result.fold(
                        onSuccess = { continuation.resume(it) },
                        onFailure = { continuation.resumeWithException(it) }
                    )
                }
            })
        }
    }

    companion object {
        @Volatile private var instance: BusApi? = null
        fun get(context: Context): BusApi = instance ?: synchronized(this) {
            instance ?: BusApi(context.applicationContext).also { instance = it }
        }
    }
}

private fun JSONArray.objects(): List<JSONObject> = List(length()) { getJSONObject(it) }

private fun JSONObject.toPattern(): Pattern = Pattern(
    id = getLong("id"),
    name = getString("name"),
    stopId = getString("stop_id"),
    stopName = getString("stop_name"),
    routes = getJSONArray("routes").objects().map {
        PatternRoute(it.getString("route_id"), it.getString("short_name"), it.getBoolean("available"))
    },
    intervals = getJSONArray("intervals").objects().map {
        TimeInterval(it.getString("start"), it.getString("end"))
    },
    days = getJSONArray("days_of_week").let { array -> List(array.length()) { array.getInt(it) } },
    lead = getInt("notify_before_min"),
    active = getBoolean("active")
)
