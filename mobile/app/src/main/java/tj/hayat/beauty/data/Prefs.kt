package tj.hayat.beauty.data

import android.content.Context
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import androidx.datastore.preferences.preferencesDataStore
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import tj.hayat.beauty.BuildConfig

private val Context.store: DataStore<Preferences> by preferencesDataStore("hayat")

/** What survives a restart: the token, the theme, who is signed in. */
class Prefs(private val context: Context) {
    private object K {
        val token = stringPreferencesKey("token")
        val theme = stringPreferencesKey("theme")
        val phone = stringPreferencesKey("phone")
        val name = stringPreferencesKey("name")
    }

    val token: Flow<String?> = context.store.data.map { it[K.token] }
    // The server is the one compiled in. It used to be editable on the
    // sign-in screen and in the profile; a customer has no business with it,
    // and an install that once pointed at a developer's laptop now comes
    // back to the shop's server on its own.
    val baseUrl: Flow<String> = context.store.data.map { BuildConfig.DEFAULT_BASE_URL }
    val theme: Flow<String> = context.store.data.map { it[K.theme] ?: "system" }
    val phone: Flow<String> = context.store.data.map { it[K.phone] ?: "" }
    val name: Flow<String> = context.store.data.map { it[K.name] ?: "" }

    suspend fun tokenNow(): String? = token.first()
    suspend fun baseUrlNow(): String = baseUrl.first()

    suspend fun setSession(token: String?, phone: String, name: String) = context.store.edit {
        if (token == null) it.remove(K.token) else it[K.token] = token
        it[K.phone] = phone
        it[K.name] = name
    }

    suspend fun setTheme(theme: String) = context.store.edit { it[K.theme] = theme }
}
