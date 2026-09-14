package tj.hayat.beauty

import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import tj.hayat.beauty.data.*

/** The API's answers, as the server sends them, must decode — with keys the app does not know. */
class ModelsTest {
    private val json = Json { ignoreUnknownKeys = true; explicitNulls = false; coerceInputValues = true }

    @Test
    fun sendMessageResponseWithPlan() {
        val text = """{"type":"plan","stage":"proposed","message_id":687,"plan":{"goal":"Уход из 3 шагов","items":[
            {"query":"очищение","picked":"INGLOT lab deep cleansing face gel","product_id":1,"price":85,"reason":"деликатный гель","extra":true}]},
            "origin":"model","unknown_top":{"a":1}}"""
        val r = json.decodeFromString(SendMessageResponse.serializer(), text)
        assertEquals("plan", r.type)
        assertEquals(687L, r.messageId)
        assertEquals(1, r.plan!!.items.size)
        assertEquals(85.0, r.plan!!.items[0].price!!, 0.0)
    }

    @Test
    fun cartDecodesStringMoneyAndOptions() {
        val text = """{"id":29,"status":"draft","goals":[{"id":1,"goal":"уход","items":[{"id":5,"query":"крем","source":"hayat:hb-online","source_name":"Онлайн","role":"core","excluded":false,
            "options":[{"product_id":83258,"id":"6135","name":"MIXSOON Bean cream","price":"186.20","stock":1,"chosen":true}],"total":"186.20"}],"missing":[],"complete":true,"total":"186.20"}],
            "shops":[{"source":"hayat:hb-online","source_name":"Онлайн","item_count":1,"total":"186.20"}],"unavailable":[],"total":"186.20","item_count":1,"points_redeemed":0,"discount":"0","to_pay":"186.20","points_earned":9}"""
        val c = json.decodeFromString(Cart.serializer(), text)
        assertEquals("186.20", c.total)
        assertEquals(83258L, c.goals[0].items[0].options[0].productId)
        assertTrue(c.goals[0].items[0].options[0].chosen)
        assertEquals(9, c.pointsEarned)
    }

    @Test
    fun routineAndContext() {
        val r = json.decodeFromString(Routine.serializer(), """{"time_of_day":"morning","steps":[{"step_no":1,"kind":"очищение","product_id":83777,"name":"LIKATO gel","price":67,"days_of_week":[1,2,3,4,5,6,7],"guide":{"amount":"горошина","how":"на влажную кожу","wait_seconds":0,"dose_ml":1}}],"total":67,"rationale":"летний режим"}""")
        assertEquals(1, r.steps.size)
        assertNotNull(r.steps[0].guide)
        val ctx = json.decodeFromString(SkinContext.serializer(), """{"weather":{"place":"Душанбе","temp_c":31.2,"humidity":19,"uv_index":6.9,"uv_max":7,"code":0,"text":"ясно","uv_level":"high"},"tips":[{"kind":"uv","text":"SPF"}],"season":{"key":"summer","title":"летний режим","why":"31°"},"cycle":null,"flags":[{"key":"sun","label":"Много солнца"}]}""")
        assertEquals("summer", ctx.season!!.key)
        assertEquals(null, ctx.cycle)
        assertEquals(7.0, ctx.weather!!.uvMax, 0.0)
    }

    @Test
    fun moneyFormatting() {
        assertEquals("186,2 с.", tj.hayat.beauty.ui.common.money(186.2).replace(" ", " "))
        assertEquals("1 200 с.", tj.hayat.beauty.ui.common.money(1200.0).replace(" ", " ").replace(" ", " "))
        assertEquals("дня", tj.hayat.beauty.ui.common.plural(3, "день", "дня", "дней"))
        assertEquals("дней", tj.hayat.beauty.ui.common.plural(12, "день", "дня", "дней"))
    }
}
