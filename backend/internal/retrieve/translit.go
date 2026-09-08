package retrieve

import (
	"strings"
	"unicode"
)

/*
 * Spelling, the way buyers actually spell.
 *
 * A brand that the catalogue writes «Vivienne Sabo» arrives in the chat as
 * «vivene sabo», «вивьен сабо» and «вивиен сабо», and a lookup that expects
 * the catalogue's spelling answers all three with «не вижу». The retriever
 * therefore matches by trigram similarity, and it matches twice: against the
 * text as written and against a plain Latin transliteration of it, so a
 * Cyrillic spelling of a Latin brand lands within a few trigrams of the
 * original.
 */

var cyrToLat = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "e", 'ж': "zh",
	'з': "z", 'и': "i", 'й': "y", 'к': "k", 'л': "l", 'м': "m", 'н': "n", 'о': "o",
	'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u", 'ф': "f", 'х': "h", 'ц': "ts",
	'ч': "ch", 'ш': "sh", 'щ': "sch", 'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu",
	'я': "ya",
}

// Normalize lowers the text, folds ё to е, strips accents from Latin letters
// (SABÓ is SABO), replaces punctuation with spaces and collapses runs of them.
func Normalize(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	space := true
	for _, r := range strings.ToLower(text) {
		switch {
		case r == 'ё':
			r = 'е'
		case r > 127 && !unicode.Is(unicode.Cyrillic, r):
			if folded, ok := latinFold[r]; ok {
				r = folded
			}
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '%' || r == ',' && false {
			b.WriteRune(r)
			space = false
			continue
		}
		if r == '.' || r == '-' || r == '\'' {
			// «dr.althea», «anti-age»: the catalogue keeps these, so does the query.
			b.WriteRune(r)
			space = false
			continue
		}
		if !space {
			b.WriteRune(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

// Translit writes Cyrillic letters in plain Latin; everything else passes.
func Translit(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	for _, r := range text {
		if lat, ok := cyrToLat[r]; ok {
			b.WriteString(lat)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// HasCyrillic reports whether any letter of the text is Cyrillic.
func HasCyrillic(text string) bool {
	for _, r := range text {
		if unicode.Is(unicode.Cyrillic, r) {
			return true
		}
	}
	return false
}

// latinFold maps the accented Latin letters a label or a phone keyboard
// produces onto their plain forms.
var latinFold = map[rune]rune{
	'á': 'a', 'à': 'a', 'â': 'a', 'ä': 'a', 'ã': 'a', 'å': 'a',
	'é': 'e', 'è': 'e', 'ê': 'e', 'ë': 'e',
	'í': 'i', 'ì': 'i', 'î': 'i', 'ï': 'i',
	'ó': 'o', 'ò': 'o', 'ô': 'o', 'ö': 'o', 'õ': 'o',
	'ú': 'u', 'ù': 'u', 'û': 'u', 'ü': 'u',
	'ç': 'c', 'ñ': 'n', 'ß': 's',
}

// Words splits normalized text into the words worth searching by: three
// letters or more, and not one of the function words a question is made of.
func Words(text string) []string {
	out := make([]string, 0, 8)
	for _, w := range strings.Fields(text) {
		w = strings.Trim(w, ".-'")
		if len([]rune(w)) < 3 || stopwords[w] {
			continue
		}
		out = append(out, w)
	}
	return out
}

var stopwords = map[string]bool{
	"что": true, "это": true, "этот": true, "эта": true, "эти": true, "вас": true, "вам": true,
	"есть": true, "нет": true, "или": true, "для": true, "как": true, "мне": true, "меня": true,
	"нужен": true, "нужна": true, "нужно": true, "хочу": true, "можно": true, "подбери": true,
	"подберите": true, "покажи": true, "покажите": true, "скажи": true, "скажите": true,
	"сколько": true, "стоит": true, "цена": true, "какой": true, "какая": true, "какие": true,
	"чем": true, "где": true, "когда": true, "тоже": true, "ещё": true, "еще": true, "только": true,
	"вместо": true, "похожее": true, "похожие": true, "что-нибудь": true, "чтонибудь": true,
	"пожалуйста": true, "здравствуйте": true, "привет": true, "спасибо": true, "давай": true,
	"давайте": true, "хорошо": true, "товар": true, "средство": true, "продаже": true,
	"наличии": true, "магазине": true, "you": true, "have": true, "the": true, "and": true,
	// Pronouns and demonstratives: what «него» refers to is in the facts
	// already, and searched by itself it finds whatever happens to rhyme.
	"него": true, "неё": true, "нее": true, "них": true, "ним": true, "ней": true, "нему": true,
	"этого": true, "этой": true, "этих": true, "этом": true, "этому": true, "такой": true,
	"такое": true, "такая": true, "такие": true, "самое": true, "самый": true, "самая": true,
	"того": true, "тот": true, "оно": true, "она": true, "они": true,
	"расскажи": true, "расскажите": true, "цене": true, "стоимость": true, "какой-нибудь": true,
	"что-то": true, "чего-нибудь": true, "другое": true, "другой": true, "другую": true,
}
