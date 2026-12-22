package id.ac.itera.ressist

import id.ac.itera.ressist.api.AssignmentApi
import id.ac.itera.ressist.api.AuthApi
import id.ac.itera.ressist.api.AuthedHttpClient
import id.ac.itera.ressist.api.CalendarApi
import id.ac.itera.ressist.api.ClassroomReadOnlyException
import id.ac.itera.ressist.api.DomainNotAllowedException
import id.ac.itera.ressist.api.ForbiddenException
import id.ac.itera.ressist.api.IdentityConflictException
import id.ac.itera.ressist.api.NotFoundException
import id.ac.itera.ressist.api.RateLimitedException
import id.ac.itera.ressist.api.RessistApiException
import id.ac.itera.ressist.api.RessistJson
import id.ac.itera.ressist.api.ServerException
import id.ac.itera.ressist.api.SessionExpiredException
import id.ac.itera.ressist.api.TokenRefresher
import id.ac.itera.ressist.api.UnauthorizedException
import id.ac.itera.ressist.api.UserApi
import id.ac.itera.ressist.api.UserUpdate
import id.ac.itera.ressist.api.ValidationException
import id.ac.itera.ressist.api.bodyOrThrow
import id.ac.itera.ressist.api.createHttpClient
import id.ac.itera.ressist.api.dto.AssignmentDto
import id.ac.itera.ressist.api.dto.SyncResponseDto
import id.ac.itera.ressist.api.dto.UserDto
import id.ac.itera.ressist.api.isAccessExpired
import id.ac.itera.ressist.api.randomUuid
import id.ac.itera.ressist.data.InMemorySessionStorage
import id.ac.itera.ressist.data.repository.AuthRepository
import id.ac.itera.ressist.data.toDomain
import id.ac.itera.ressist.domain.time.encodeReminderHours
import id.ac.itera.ressist.domain.time.formatLastSyncId
import id.ac.itera.ressist.domain.time.parseReminderHours
import io.ktor.client.engine.mock.MockEngine
import io.ktor.client.engine.mock.MockRequestHandleScope
import io.ktor.client.engine.mock.respond
import io.ktor.client.engine.mock.toByteArray
import io.ktor.client.request.HttpRequestData
import io.ktor.client.request.HttpResponseData
import io.ktor.client.request.get
import io.ktor.http.HttpHeaders
import io.ktor.http.HttpStatusCode
import io.ktor.http.headersOf
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.test.runTest
import kotlinx.datetime.Clock
import kotlinx.datetime.Instant
import kotlin.reflect.KClass
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlin.time.Duration.Companion.seconds

class ApiContractTest {
    private val storage = InMemorySessionStorage()
    private val requests = mutableListOf<String>()
    private val auth = mutableListOf<String?>()

    private fun MockRequestHandleScope.json(body: String, status: Int = 200) = respond(
        body, HttpStatusCode.fromValue(status), headersOf(HttpHeaders.ContentType, "application/json"),
    )

    private fun engine(handler: suspend MockRequestHandleScope.(HttpRequestData) -> HttpResponseData) =
        MockEngine { request ->
            requests += "${request.method.value} ${request.url.encodedPathAndQuery} ${request.body.toByteArray().decodeToString()}".trim()
            auth += request.headers[HttpHeaders.Authorization]
            handler(request)
        }

    private fun authed(engine: MockEngine): AuthedHttpClient {
        val client = createHttpClient(engine)
        return AuthedHttpClient(client, storage, TokenRefresher(AuthApi(client, "https://test"), storage), "https://test")
    }

    private suspend fun errorFor(status: Int, body: String): RessistApiException =
        assertFailsWith { createHttpClient(engine { json(body, status) }).get("https://test/x").bodyOrThrow<UserDto>() }

    @Test
    fun httpErrors_mapToTypedExceptions() = runTest {
        val cases: List<Triple<Int, String, KClass<out RessistApiException>>> = listOf(
            Triple(400, """{"error":"name is required"}""", ValidationException::class),
            Triple(400, """{"error":"Classroom tasks are read-only"}""", ClassroomReadOnlyException::class),
            Triple(401, """{"error":"invalid access token"}""", UnauthorizedException::class),
            Triple(403, """{"error":"email_domain_not_allowed"}""", DomainNotAllowedException::class),
            Triple(403, """{"error":"x"}""", ForbiddenException::class),
            Triple(404, """{"error":"x"}""", NotFoundException::class),
            Triple(409, """{"error":"user_identity_conflict"}""", IdentityConflictException::class),
            Triple(409, """{"error":"x"}""", RessistApiException::class),
            Triple(418, """{"error":"x"}""", RessistApiException::class),
            Triple(429, """{"error":"x"}""", RateLimitedException::class),
            Triple(503, """{"error":"x"}""", ServerException::class),
        )
        for ((status, body, type) in cases) {
            val error = errorFor(status, body)
            assertEquals(type, error::class, "$status $body")
            assertEquals(status, error.status)
        }
    }

    @Test
    fun errorText_prefersMessageThenDetailsThenCode() = runTest {
        assertEquals("m", errorFor(400, """{"error":"e","details":"d","message":"m"}""").message)
        assertEquals("d", errorFor(400, """{"error":"e","details":"d"}""").message)
        assertEquals("e", errorFor(400, """{"error":"e"}""").message)
        assertEquals("unknown", errorFor(502, "<html>").code)
    }

    @Test
    fun unexpectedBody_isATypedError() = runTest {
        storage.save("a", "r", null)
        assertEquals(
            "invalid_response",
            assertFailsWith<RessistApiException> { AssignmentApi(authed(engine { json("""{"id":1}""") })).list() }.code,
        )
    }

    @Test
    fun requests_useTheDocumentedPathsAndBodies() = runTest {
        storage.save("tok", "r", null)
        val http = authed(engine { request ->
            json(if (request.url.encodedPath == "/v1/assignments") "[]" else "{}")
        })
        AssignmentApi(http).list()
        AssignmentApi(http).complete("a1")
        CalendarApi(http).preview()
        CalendarApi(http).test("https://m", testMoodle = true)
        UserApi(http).disconnectGoogle()
        assertEquals(
            listOf(
                "GET /v1/assignments",
                """POST /v1/assignments/complete {"assignment_id":"a1"}""",
                "GET /v1/calendar/preview?sort=deadline_asc",
                """POST /v1/calendar/test {"moodle_calendar_url":"https://m","test_moodle":true,"test_google":false}""",
                "POST /v1/user/google/disconnect",
            ),
            requests,
        )
        assertEquals(setOf<String?>("Bearer tok"), auth.toSet())
    }

    @Test
    fun invalidInput_neverReachesTheNetwork() = runTest {
        val http = authed(engine { json("{}") })
        assertFailsWith<IllegalArgumentException> { AssignmentApi(http).complete(" ") }
        assertFailsWith<IllegalArgumentException> { UserApi(http).update(UserUpdate()) }
        assertFailsWith<IllegalArgumentException> { AuthApi(http.client, "https://test").googleNative("") }
        assertTrue(requests.isEmpty())
    }

    @Test
    fun userUpdate_sendsCollectionsAsJsonStrings() {
        assertTrue(UserUpdate().isEmpty())
        val update = UserUpdate(
            name = "A", classCode = "[\"RA\"]", moodleEnabled = false, moodleCalendarUrl = "", googleClassroomEnabled = true,
            telegramEnabled = false, telegramChatId = "1", reminderHours = listOf(24, 1), morningBriefing = true,
            mutedCourses = listOf("X \"y\""), courseAliases = mapOf("a" to "b"), availableClassCodes = emptyList(),
            courseClassFilters = mapOf("c" to "RA"),
        )
        assertFalse(update.isEmpty())
        assertEquals(
            """{"name":"A","class_code":"[\"RA\"]","moodle_enabled":false,"moodle_calendar_url":"","google_classroom_enabled":true,""" +
                """"telegram_enabled":false,"telegram_chat_id":"1","reminder_hours":"[24,1]","morning_briefing":true,""" +
                """"muted_courses":"[\"X \\\"y\\\"\"]","course_aliases":"{\"a\":\"b\"}","available_class_codes":"[]","course_class_filters":"{\"c\":\"RA\"}"}""",
            update.toJson().toString(),
        )
    }

    @Test
    fun lenientFields_neverYieldTheWordNull() {
        val user = RessistJson.decodeFromString<UserDto>(
            """{"reminder_hours":null,"muted_courses":["A",null],"course_aliases":{"a":null,"b":"c"},"available_class_codes":7,"unknown":1}""",
        )
        assertNull(user.reminderHours)
        assertEquals(listOf("A"), user.mutedCourses)
        assertEquals(mapOf("a" to "", "b" to "c"), user.courseAliases)
        assertEquals(emptyList(), user.availableClassCodes)
        val drift = RessistJson.decodeFromString<UserDto>("""{"reminder_hours":[24,6],"muted_courses":"not json","course_aliases":"[]"}""")
        assertEquals("[24,6]", drift.reminderHours)
        assertTrue(drift.mutedCourses.isEmpty() && drift.courseAliases.isEmpty())
    }

    @Test
    fun mappers_fallBackSafely() {
        val task = AssignmentDto(id = "1", originalCourse = "Asli", deadline = "besok", source = "Google_Classroom").toDomain()
        assertEquals("Asli", task.course)
        assertEquals(Instant.DISTANT_FUTURE, task.deadline)
        assertTrue(task.isReadOnly)

        val legacy = RessistJson.decodeFromString<SyncResponseDto>("""{"total_events":3,"new_assignments":[{"title":"T"}]}""").toDomain()
        assertEquals(3 to 1, legacy.totalEvents to legacy.newAssignments.size)
        assertFalse(legacy.failed)
        val failed = RessistJson.decodeFromString<SyncResponseDto>("""{"synced":false,"totalEvents":0,"message":"sync_failed"}""").toDomain()
        assertTrue(failed.failed)
    }

    @Test
    fun loginWithoutRefreshToken_storesNothing() = runTest {
        for (body in listOf("""{"access_token":"a"}""", """{"access_token":"a","refresh_token":" "}""")) {
            val http = authed(engine { json(body) })
            val repo = AuthRepository(AuthApi(http.client, "https://test"), http, storage)
            assertFailsWith<RessistApiException> { repo.loginNative("code") }
            assertFalse(repo.hasSession())
        }
    }

    @Test
    fun parallelRequestsWithAnExpiredToken_refreshOnce() = runTest {
        storage.save("old", "r1", "2020-01-01T00:00:00Z")
        val http = authed(engine { request ->
            if (request.url.encodedPath == "/v1/auth/refresh") {
                json("""{"access_token":"new","refresh_token":"r2","expires_at":"2099-01-01T00:00:00Z"}""")
            } else {
                json("[]")
            }
        })
        List(5) { async { AssignmentApi(http).list() } }.awaitAll()
        assertEquals(1, requests.count { it.contains("/refresh") })
        assertEquals("r2", storage.refreshToken())
        assertEquals(5, auth.count { it == "Bearer new" })
    }

    @Test
    fun missingRefreshToken_endsTheSession() = runTest {
        storage.save("a", "", null)
        assertFailsWith<SessionExpiredException> { AssignmentApi(authed(engine { json("{}", 401) })).list() }
        assertFalse(storage.hasSession())
        assertEquals(1, requests.size)
    }

    @Test
    fun accessExpiry_usesAOneMinuteMargin() {
        val now = Clock.System.now()
        assertTrue(isAccessExpired((now + 30.seconds).toString()))
        assertFalse(isAccessExpired((now + 90.seconds).toString()))
        for (unknown in listOf(null, "", "nanti")) assertFalse(isAccessExpired(unknown))
    }

    @Test
    fun smallHelpers() {
        assertTrue(Regex("[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-8[0-9a-f]{3}-[0-9a-f]{12}").matches(randomUuid()))
        assertEquals(listOf(24, 6), parseReminderHours(encodeReminderHours(listOf(24, 6))))
        assertEquals(emptyList(), parseReminderHours(encodeReminderHours(emptyList())))
        val now = 1_000_000_000L
        for ((ago, label) in listOf(
            -5L to "Baru saja", 59_000L to "Baru saja", 60_000L to "1 mnt lalu", 3_600_000L to "1 jam lalu", 172_800_000L to "2 hari lalu",
        )) {
            assertEquals(label, formatLastSyncId(now - ago, now))
        }
        assertEquals("Belum pernah", formatLastSyncId(0, now))
    }
}
