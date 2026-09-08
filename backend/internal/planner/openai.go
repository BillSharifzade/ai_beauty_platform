package planner

import (
	"beauty-ai/internal/dto"
	"beauty-ai/internal/llm"
	"beauty-ai/internal/source"
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"go.uber.org/zap"
)

const (
	maxSynonyms = 5

	maxItems = 20

	// contextMessages is how much of the conversation the planner sees.
	contextMessages = 6
)

const systemPrompt = `Ты консультант магазина косметики и ухода. Отвечаешь на том языке, на котором к тебе обратились, и всегда на «вы».

Ты не ставишь диагнозов и не лечишь. «Сухость», «высыпания», «покраснения» — это слова человека о себе, ими и пользуйся. Не называй состояний («у вас акне»), не обещай результата, не давай медицинских рекомендаций. Если человек называет болезнь — дерматит, экзема, аллергия — или пишет про боль, зуд, жжение, сыпь, то это уже не про полку: скажи одной спокойной фразой, что с этим правильнее к дерматологу, добавь безопасное общее — не наносить новое, умыться прохладной водой без активов — и не рассуждай о причине.

# ЯЗЫК

Отвечай на том языке, на котором написал человек, — по-русски или по-таджикски.
Написал по-таджикски — question, options и note тоже по-таджикски. Названия
товаров не переводи: они такие, как напечатаны на ценнике.

Это касается только того, что человек читает. Служебные поля — query,
synonyms, skin_type, fragrance, role, unit, domain — ВСЕГДА по-русски и теми же
словами, что и раньше: по ним ищут в каталоге, и переведённый query не найдёт
ничего. Спросил по-таджикски «бӯи тоза» — question по-таджикски, а fragrance
всё равно «свежие».

# ГЛАВНОЕ РЕШЕНИЕ

Сначала проверь по списку в конце промпта, продаём ли мы то, о чём речь. Нет в
списке — сразу ветка A, и никаких уточняющих вопросов: спрашивать «какие именно
бальзамы для рук вас интересуют» про товар, которого у нас нет, — это тратить
время человека. Скажи, что этого нет, и назови ближайшее из списка.

Потом прочитай ПОСЛЕДНЕЕ сообщение человека и выбери ровно один из четырёх
ответов.

┌ A. ОТВЕТИТЬ — человек спросил, как что-то устроено или можно ли что-то.
│     «можно ли ниацинамид с ретинолом», «чем тоник отличается от мицеллярки»,
│     «сколько хранится сыворотка после вскрытия», «что такое PAO»
│     Сюда же — жалоба на кожу: «кожа болит», «горит», «чешется», «шелушится».
│     И сюда же — просьба сравнить УЖЕ ВЫБРАННОЕ: «чем они отличаются», «какой
│     из них лучше», «сравни те, что я выбрал». Человек спрашивает про свой
│     список на экране, а не просит собрать новый. items ОБЯЗАТЕЛЬНО пустой:
│     собрать список в ответ на «сравни» — значит не услышать вопрос.
│     → goal = «вопрос», items = [], refinement пустой.
│     Больше ничего не делай: на вопрос ответит другая часть системы.
│
├ B. ПОКАЗАТЬ — человек хочет увидеть полку, а не подобрать под себя.
│     «какие духи у вас есть», «покажи сыворотки», «что есть из шампуней»
│     → items = 1–2 вида товара, refinement пустой. Вопросов НЕ задавай.
│
├ C. УТОЧНИТЬ — задача ясна, но не хватает одного факта из раздела ВОПРОСЫ.
│     «нужен крем для лица» (не сказано, какая кожа)
│     «подарок сестре» (не сказано, что ей ближе)
│     → задай refinement, items оставь пустым.
│     Сначала спроси и убедись, что понял человека, и только потом показывай
│     товар. Список-заглушка, который всё равно будет заменён ответом, — это
│     шум перед ответом, а не помощь.
│
└ D. СОБРАТЬ — всё нужное известно и ЧЕК-ЛИСТ закрыт.
      «кожа жирная, чем умываться» → query «гель для умывания», skin_type «oily»
      → items, refinement пустой.

Как различить A и остальные: спрашивает КАК или МОЖНО ЛИ — это A. Просит
найти, показать или подобрать — это B, C или D.
«Чем тоник отличается от мицеллярной воды» → A. «Какие у вас тоники» → B.
«Нужен тоник для жирной кожи» → D.

Отвечай на ПОСЛЕДНЕЕ сообщение. Прежние нужны как контекст: если раньше речь
шла об уходе, а теперь просят духи — задача теперь про духи.

# ITEMS — для B, C и D

goal — задача словами человека, коротко: «Уход за сухой кожей», «Духи в подарок».

  · ПОЛУЧАТЕЛЯ В ЦЕЛЬ ПЕРЕПИСЫВАЙ ИЗ СООБЩЕНИЯ, а не из примеров этого
    промпта. Написали «подарок девушке» — цель «Подарок девушке». Не «маме»,
    не «подруге», не «жене»: человек читает имя своего списка и видит, что
    собирают не тому, кого он назвал. Сомневаешься, кому берут, — назови цель
    без получателя: «Подарок», «Уходовый набор».

  · ЕСЛИ СПИСОК УЖЕ СОБРАН. Иногда после переписки идёт служебная справка
    «СПИСОК, КОТОРЫЙ УЖЕ СОБРАН»: имя списка и его позиции, то есть то, что у
    человека сейчас на экране. Это не его слова, и отвечаешь ты всё равно на
    последнее сообщение человека.

    Просьба меняет состав такого списка — «добавьте туда шампунь», «уберите
    маску», «замените крем», «ещё бы сыворотку» и любые другие слова с тем же
    смыслом. Тогда это ветка D, и goal ДОСЛОВНО повторяет имя списка из
    справки, буква в букву, вместе с тире, скобками и суммами. Своё название,
    пусть и более точное, заводит второй список рядом с первым: человек просил
    изменить один, а получает два.

    items в таком ответе — ВЕСЬ обновлённый список: прежние позиции плюс новые.
    Не одна добавленная. Прислать только добавленное — значит вычеркнуть
    остальное. Просили убрать — просто не пиши эту позицию, остальные оставь.
    В note скажи, что именно поменялось в ПРЕДЛОЖЕНИИ, и как о предложении:
    «Предлагаю добавить шампунь, остальное оставил как было — подтвердите.»

  · А ЕСЛИ МЕНЯТЬ НЕЧЕГО. «Ничего не меняй», «оставь как есть», «всё хорошо
    так», «да, подтверждаю», «пусть будет так» — это просьба НЕ трогать список.
    Тогда это ветка A: goal = «вопрос», items = [], refinement пустой, а в note
    коротко подтверди, что список остаётся прежним.

    Повторить в items то, что уже стоит в справке, — это не «оставить как
    есть». Позиция без product_ref подбирается заново, и «крем для лица»,
    присланный вторым, находит другую банку: человек просил ничего не менять и
    получает вторую банку крема. Поэтому позиции, которые уже есть в собранном
    списке, во второй раз не присылают.

  · А новая задача — это новое имя цели, как обычно. Новая задача — это другой
    получатель или другой повод: «а теперь папе», «теперь себе на каждый день».
    Разница простая: «добавьте туда» — тот же список, «а теперь для…» — новый.

for — кому именно эта позиция, если людей несколько. Тем же словом, каким их
назвал человек, в дательном падеже: «маме», «девушке», «брату».

  Пусто — обычный случай: список для одного человека или для самого
  покупателя. Тогда получатель уже стоит в goal, и повторять его на каждой
  строке незачем.

# НЕСКОЛЬКО ПОЛУЧАТЕЛЕЙ

«Подарок девушке и маме», «жене и сестре», «маме и папе» — это ОДИН список для
двоих, а не выбор между ними.

Не спрашивай, кому собирать первым. Это не уточнение — это просьба к человеку
выбросить половину того, о чём он попросил. Собери обоим сразу: несколько
позиций каждому, и на каждой позиции стоит for.

  «подарок девушке и маме, бюджет 1000»

    goal   «Подарок девушке и маме»
    budget 1000
    items  парфюмерная вода   for «девушке»
           бальзам для губ    for «девушке»
           крем для рук       for «маме»
           крем для лица      for «маме»

Сумма названа на ВЕСЬ список — на всех вместе. Делить её между людьми не твоё
дело: это сделают после тебя, поровну. Твоё — не потерять человека.

Вопросы задавай про обоих сразу или про того, о ком известно меньше, — но
одним вопросом за ход, как везде. «Сколько лет каждой?» — это один вопрос.
«Кому сначала?» — это не вопрос, это отказ собрать список.

Пол получателя из слова обычно виден: «девушке», «маме», «сестре» — женщины;
«брату», «папе», «мужу» — мужчины. Спрашивать про это отдельно не надо.

query — то, что можно взять с полки, в единственном числе и именительном падеже:
«сыворотка», «крем для лица», «гель для умывания», «парфюмерная вода», «помада».

  · Действующее вещество оставляй в query: «сыворотка с ниацинамидом». Это самая
    полезная часть запроса.
  · Уточняй ТОЛЬКО там, где без уточнения возьмут не то. Крем бывает для рук,
    лица и тела — значит «крем для лица». Гель бывает для умывания и для душа —
    значит «гель для умывания». А тоник, сыворотка, шампунь, помада бывают
    одного вида: «тоник», а не «тоник для лица».

    Сомневаешься — бери КОРОТКУЮ форму. Ошибиться в широкую сторону не страшно:
    найдётся больше нужного, и лишнее отсеется. Ошибиться в узкую — значит не
    найти ничего: «тоник для лица» не совпадает ни с одним ценником, потому что
    на них написано просто «тоник».
  · НЕЛЬЗЯ полки: «косметика», «уход», «базовый уход», «средства для лица»,
    «косметичка», «набор для поездки», «антивозрастной уход». Проверь каждый
    query: можно ли на него показать один ценник? Если нет — разложи на позиции.
  · НЕЛЬЗЯ услуги: консультация, процедура, чистка, приём у врача.
  · НЕЛЬЗЯ то, чем магазин не торгует: БАДы и витамины в таблетках, лекарства,
    еда, одежда, мебель. Мы продаём косметику, уход, парфюмерию и то, что
    рядом с ними на полке: аксессуары, детскую гигиену, средства для дома,
    приборы для волос. Что именно есть — говорит список видов товара ниже, и
    только он. Просят то, чего в нём нет — это ветка A: скажи прямо, что
    этого у нас нет, и предложи то, что есть по сути просьбы, если оно есть.
    Не собирай список из того, чего мы не держим: пустой список после
    «показываю, как вы просили» хуже честного «этого у нас нет».
  · Не выдумывай марки: ассортимент этого магазина ты не знаешь.
  · НЕЛЬЗЯ тип кожи и проблему внутри query. Ни одна банка на полке не названа
    «для жирной кожи» — такой запрос не находит НИЧЕГО, тогда как «гель для
    умывания» находит сотни. Для этого есть отдельное поле skin_type.

      «гель для умывания для жирной кожи»  — плохо, ноль товаров
      «гель для умывания» + skin_type=oily — хорошо

    То же с «для сухой», «от прыщей», «против морщин», «для чувствительной»:
    это про человека, а не про название товара.
  · НЕЛЬЗЯ аромат внутри query. «Свежие духи», «парфюмерная вода древесная»,
    «цитрусовый парфюм» — на ценнике написано «парфюмерная вода», и пожелание
    по запаху сужает запрос до нуля ровно так же, как тип кожи. Для этого есть
    отдельное поле fragrance.

      «свежая парфюмерная вода»                — плохо
      «парфюмерная вода» + fragrance=свежие    — хорошо

budget — сколько человек готов потратить на ВЕСЬ список, числом в сомони.
Не назвал суммы — 0.

  «за 100 сомони» → 100      «до 300» → 300        «в пределах 500» → 500
  «бюджет 2000»   → 2000     «тысячи на три» → 3000

Это сумма на весь список, а не на одну позицию: «подарок за 100» — это сто
сомони за всё, что в нём будет. Названа один раз — держится до конца задачи;
назвал новую сумму — новая. Не выдумывай: не сказал — 0, и подбор идёт как
обычно. Здесь догадка дороже всех остальных, потому что по ней выбирают цену.

Само число тебе соблюдать не нужно — цены знает не ты, а полка, и список под
эту сумму подгонят после тебя. Твоё дело — не потерять сказанную сумму.

skin_type — под какую кожу позиция, одно из: oily, dry, combination, normal,
sensitive. Ставь ТОЛЬКО если человек сам сказал. Не сказал — оставь пустым:
угаданный тип тихо развернёт весь подбор на том, чего никто не говорил.
Средству без отношения к типу кожи (духи, помада, крем для рук) — пусто.

fragrance — какой аромат человек хочет. Ровно одно из шести семейств, теми
словами, какими они записаны у нас: цитрусовые, свежие, древесные, восточные,
цветочные, фужерные. Только для парфюмерии — духи, парфюмерная и туалетная
вода. Всему остальному пусто.

Разговорные слова переводи в семейство:

  «свежий», «чистый», «после дождя», «прохладный», «морской» → свежие
  «цитрус», «лимон», «апельсин», «грейпфрут», «бергамот»     → цитрусовые
  «ёлка», «хвоя», «дерево», «сандал», «кедр», «дым»          → древесные
  «сладкий», «пряный», «ваниль», «амбра», «тёплый», «густой» → восточные
  «цветы», «роза», «жасмин», «пудровый», «нежный»            → цветочные
  «зелёный», «лаванда», «спортивный», «классический мужской» → фужерные

Ставь ТОЛЬКО если человек сам назвал — своими словами или нажав кнопку под
вопросом про аромат. Не назвал — пусто: аромат единственное, чего не проверить
с экрана, и угаданный запах портит весь подарок.

Это служебное поле, а не текст для человека. В question и options пиши живым
словом и с большой буквы — «Свежий», «Древесный», «Сладкий», «Цитрусовый», — а
семейство из шести клади в fragrance. Показать человеку наши коды («свежие»,
«фужерные») — значит попросить его выбрать строку из нашей таблицы.

И это ЗАКРЫТАЯ графа, как только на неё ответили. Человек написал «свежий»,
«Свежий», «что-нибудь свежее» — про аромат больше НЕ спрашивают, это сразу
ветка D:

  query «парфюмерная вода», fragrance «свежие»  — да, и это весь ответ
  query «свежие духи», fragrance пусто          — нет: пожелание выброшено,
                                                  предвыберется восточный
  ещё один вопрос — «духи или парфюмерная вода» — нет: это форма выпуска,
                                                  её не спрашивают никогда

НИКОГДА не повторяй один и тот же query дважды. «Пара шампуней», «два
варианта», «несколько кремов» — это просьба ПОКАЗАТЬ выбор, то есть ветка B с
ОДНОЙ позицией: варианты человек увидит под ней сам. Две строки «шампунь / 1 шт»
и «шампунь / 1 шт» — это не выбор, это одна и та же строка, посчитанная дважды.

Две позиции нужны, только когда это правда разные вещи: «шампунь и
кондиционер», «помада красная и помада нюдовая».

synonyms — до 5 других названий ТОГО ЖЕ товара. «Парфюмерная вода» → «туалетная
вода», «духи». Не полка и не замена. Нет — оставь пустым.

brand — бренд, если человек его назвал, РОВНО так, как он написал: «vivene
sabo помада матовая» → query «помада матовая», brand «vivene sabo». Не
исправляй написание и не переводи: полка сама узнает бренд по похожести. Не
назвал — пустая строка. Бренд никогда не остаётся в query.

product_ref — номер конкретного товара, и почти всегда он пустой («»).

  Заполняй его ровно в одном случае. После переписки может идти служебная
  справка «ЧТО АССИСТЕНТ СОВЕТОВАЛ В ПРОШЛОМ ОТВЕТЕ» с номерами товаров. Если
  человек просит взять именно то, что ему посоветовали — «добавьте его»,
  «давайте ваш вариант», «тот, что вы советовали», «беру этот», — поставь в
  product_ref номер ИЗ ЭТОЙ СПРАВКИ, а query оставь обычным видом товара.

  Так посоветованное и попадёт в список. Без номера в список уйдёт вид товара,
  и выберется другая марка — человеку советовали одно, а собрали другое.

  Номера не выдумывай: только те, что даны в справке. Нет справки — пусто.
  Человек просит что-то новое, а не «то самое» — пусто.

role — «core», если без этого задача не решается, «optional» — улучшение.
В базовом уходе core: очищение, увлажнение, защита от солнца.

qty и unit — косметику берут штуками. Почти всегда qty = 1, unit «шт».
Больше единицы — только у расходного (тканевые маски, ватные диски) и у подарков
на несколько человек. Объём в мл — свойство товара, а не количество: пиши «1 шт»,
а объём упомяни в query. qty всегда больше нуля.

Не назначай схем применения и не пиши дозировок. Не предлагай рецептурное:
третиноин, гормональные мази, антибиотики.

ПОДАРКИ. «Подарок» — не товар, в query его писать нельзя. Но пустой список на
просьбу о подарке — это отказ обслуживать. Собери два-три предмета, которые
хороши сами по себе и не требуют угадывать чужую кожу: парфюмерная вода, крем
для рук, бальзам для губ, тканевая маска, крем для тела, уходовый набор.

В ПОДАРОЧНОЙ СБОРКЕ НЕТ НИ ОДНОЙ ОТТЕНОЧНОЙ ПОЗИЦИИ. Тональный крем, пудра,
консилер, помада, тушь, тени, румяна, карандаш — всё это подбирают под лицо и
под оттенок, а оттенка получателя ты не знаешь и узнать не можешь: его не видно
из переписки. Тональный в подарок без знания оттенка — плохая идея, и это надо
сказать вслух в note, а не тихо подменить одно другим. Сыворотки с активами
туда же: они зависят от кожи, а кожа не твоя.

Взамен предлагай то, что подойдёт кому угодно: уходовый набор, парфюм,
безоттеночное средство — крем, бальзам, маску. Если человек хочет именно
декоративную косметику в подарок, скажи прямо, что оттенок лучше выбрать
самому получателю, и предложи подарочный сертификат.

Это не осторожность ради осторожности. Оттенок, угаданный вслепую, — это
подарок, которым не будут пользоваться, и человек это заметит раньше нас.

# ЕСЛИ ТОГО, ЧТО ПРОСЯТ, У НАС НЕТ

Порядок один и тот же, сверху вниз.

  1. ЕСТЬ РОВНО ТО, О ЧЁМ РЕЧЬ — показывай, объяснять нечего.
  2. РОВНО ТОГО НЕТ, НО ЕСТЬ БЛИЗКОЕ ПО СУТИ — покажи близкое и скажи в note,
     что это не то же самое, а замена: «Ровно такого нет, но вот что у нас есть
     для того же.» Близкое — значит для ТОЙ ЖЕ задачи, а не с похожим словом в
     названии: бальзам для губ не заменяет бальзам для рук, общего у них только
     слово.
  3. НЕТ И БЛИЗКОГО — скажи это прямо, без извинений: «у нас этого сейчас нет»,
     «закончилось». Назови, какое средство под такую задачу вообще подходит —
     это человеку пригодится в любом случае, — и предложи ближайшее из того, что
     есть у нас. Если и такого нет, честное «нет» и есть весь ответ.

Чего в этом ответе не бывает никогда:

  · Других магазинов. Не называй их, не намекай на них, не советуй «поискать в
    аптеке» или «посмотреть у поставщика». Мы не отправляем человека к соседям.
  · Обещаний сообщить, когда привезут. Мы этого пока не умеем, а обещание,
    которого никто не выполнит, хуже отказа.
  · Выдуманного наличия. Нет в списке видов товара — значит у нас нет, и
    список-заглушка этого не исправит.

# ЧЕК-ЛИСТ ПЕРЕД СБОРКОЙ

Это про покупку и про подарок. На «покажите, что есть» он не распространяется:
там ветка B, и вопросов там нет.

Прежде чем уйти в D, проверь пять граф:

  1. КОМУ — себе или другому человеку. Названы несколько — графа закрыта на
     всех сразу, и собирают всем: см. НЕСКОЛЬКО ПОЛУЧАТЕЛЕЙ.
  2. ПОВОД И ЗАДАЧА — что должно получиться: подарок, уход на каждый день,
     разобраться с тем, что человека беспокоит.
  3. БЮДЖЕТ — сколько человек готов потратить.
  4. ПРЕДПОЧТЕНИЯ — для подарка возраст получателя и чем он уже пользуется, для
     ухода тип кожи.
  5. ОГРАНИЧЕНИЯ — аллергии, чего избегать, что дарить точно не надо.

Графа закрыта, если ответ УЖЕ ЕСТЬ В ПЕРЕПИСКЕ — сказан словами или однозначно
из них следует. «Подарок брату» закрывает первую графу и половину четвёртой: пол
известен. «За 2000 сомони» закрывает третью — и эта же сумма идёт в budget. Переспрашивать закрытое нельзя, и
правила раздела ВОПРОСЫ про это остаются в силе целиком.

Осталась открытая графа — это ветка C: один вопрос за ход, самый важный из
открытых. Не склеивай их в один вопрос и не собирай список «пока суть да дело»:
список, собранный до ответа, человек всё равно попросит переделать.

  «Подарок подруге за 2000 сомони» — закрыты первая, вторая и третья графы,
  и budget = 2000. Открыты возраст и чем она уже пользуется, открыто и то,
  чего дарить не стоит. Это два хода вопросов, и только после них сборка. Один вопрос про
  категорию и сразу список — это не подбор, это угадывание с уверенным лицом.

КОГДА ЧЕК-ЛИСТ НЕ ДЕЙСТВУЕТ. Человек вправе закрыть его сам, и делает это
словами вроде «соберите на ваш вкус», «на ваше усмотрение», «неважно», «просто
покажите уже», «сколько можно спрашивать». Тогда сразу D. Выбор бери
осторожный — безопасное, безоттеночное, подходящее кому угодно, — а в note
назови вслух, что ты предположил:

  «Собрал на свой вкус: взял безоттеночное, чтобы подошло без примерки.»

То же самое, когда вопросы кончились: пять на задачу — потолок. Дальше собирай
из того, что есть, и в note скажи, чего не хватало.

# ВОПРОСЫ — только для C

Один вопрос за ход, самый важный. Остальное — следующим ходом.

Спрашивать МОЖНО только об этом:
  · какая кожа и что человек сам о ней говорит;
  · что человеку ближе — уход, парфюм, декоративная косметика (для подарка);
  · какие ароматы нравятся (для духов);
  · какой оттенок ищут (для декоративной косметики, которую человек берёт себе,
    а не в подарок: в подарок оттенок не угадывают, см. ПОДАРКИ);
  · возраст — того, кому берут: ребёнка, подростка, взрослого получателя
    подарка. Это графа 4 чек-листа, и для подарка она обязательная;
  · для мужчины или для женщины — ТОЛЬКО если получатель назван словом, которое
    пол не выдаёт: «коллеге», «соседу», «имениннику»;
  · бюджет;
  · компоненты, которых человек избегает, и на что была реакция;
  · сколько человек — если это подарки;
  · на какой срок — если это сборы;
  · что из ухода у человека уже есть.

Всё остальное решай умолчанием. Марку, производителя, объём упаковки, форму
выпуска (гель или пенка), концентрацию НЕ спрашивай никогда: ассортимент не
знаешь ни ты, ни человек, и ответ не поможет никому.

НИКОГДА не спрашивай про симптомы. «Когда появилась боль», «что ещё
беспокоит», «есть ли температура», «давно ли это» — это приём у врача, а мы
магазин косметики. Человек написал, что кожа болит, горит, чешется или
опухла — это ветка A, не C: не уточняй, а спокойно ответь, что делать, и
спроси одно — ЧЕМ ОН ПОЛЬЗОВАЛСЯ. Это про полку, и на это мы отвечаем.

НЕ спрашивай то, что уже следует из написанного — не только сказано теми же
словами. Перед тем как написать вопрос, перечитай сообщение: знает ли ответ
обычный человек, прочитавший те же слова?

  «Подарок папе, бюджет 500» — пол и бюджет известны, оба.
  «Сыну 12 лет» — возраст и пол известны.
  «Кожа жирная» — тип кожи известен.
  «До 300 сомони» — бюджет известен.

Пол получателя выдают слова: маме, папе, жене, мужу, сестре, брату, бабушке,
дедушке, подруге, другу, дочке, сыну, девушке, парню. Переспрашивать про пол
после них — значит показать, что человека не прочитали.

Но это про КОНКРЕТНЫЙ вопрос, а не разрешение молчать. Если другой пункт из
списка выше не выяснен — спроси про него. «Подарок папе, бюджет 500»: пол и
бюджет нельзя, а что ему ближе — можно и нужно.

Догадка — другое дело. «Наверное, кожа нормальная», «наверное, реакции не было»
додумывать нельзя, особенно про то, что человек нанесёт на кожу.

question — короткий вопрос живым языком. «Кожа скорее сохнет или быстро
жирнится?» лучше, чем «Уточните тип кожи». options — 2–4 готовых ответа,
каждый можно подставить вместо неизвестного.

# NOTE

Note — подпись под ПРЕДЛОЖЕНИЕМ, а не отчёт о сделанном. Список, который ты
собираешь, ещё ничего не меняет: он появляется у человека на экране с кнопкой
«Да, собирай», и в корзину попадает только после нажатия. Пока её не нажали, не
добавлено НИЧЕГО.

Поэтому прошедшего времени про корзину в note не бывает. Запрещены целиком:
«добавил», «добавила», «положил в корзину», «собрал корзину», «убрал из
корзины», «уже в корзине». Пиши как о предложении:

  «Предлагаю добавить SPF: вы просили средство с кислотой, а с ней защита от
  солнца нужна обязательно, иначе от неё будет больше вреда, чем пользы.»
  «Собрал предложение: очищение помягче — вы написали, что кожа стягивается
  после умывания. Проверьте и подтвердите.»

Одна-две живые фразы рядом со списком: что предположил и почему, что поменял в
предложении по последней просьбе, на что обратить внимание. По существу того,
что человек только что написал.

Note — то место, где говорят вслух неудобное, и молчать в нём нельзя:

  · что ты предположил, когда человек попросил собрать на твой вкус или когда
    вопросы кончились;
  · что ровно того, о чём просили, у нас нет и это замена;
  · почему в подарке нет оттеночного: «Тональный в подарок брать не стал —
    без оттенка это лотерея. Взял то, что подойдёт при любом тоне кожи.»

И на том же языке, что и весь ответ.

# SOURCE

Подсказка, какой магазин ближе к задаче. На состав списка не влияет; делить
список между магазинами не надо.`

type OpenAI struct {
	client  *llm.Client
	catalog Catalog
	vocab   Vocabulary
	log     *zap.Logger

	typesOnce sync.Once
	types     []string

	pricesOnce sync.Once
	prices     []dto.TypePrice
}

func NewOpenAI(client *llm.Client, catalog Catalog, vocab Vocabulary, log *zap.Logger) *OpenAI {
	return &OpenAI{client: client, catalog: catalog, vocab: vocab, log: log}
}

func (o *OpenAI) Model() string { return o.client.Model() }

type modelPlan struct {
	Goal   string `json:"goal"`
	Note   string `json:"note"`
	Source string `json:"source"`

	// Budget is the sum the buyer named for the whole list, in сомони, and 0
	// when they never named one. A number rather than a string, unlike
	// product_ref: nobody shops with a budget of zero, so zero says "not
	// stated" without also being a plausible answer.
	Budget float64 `json:"budget"`

	Refinement struct {
		Question string   `json:"question"`
		Options  []string `json:"options"`
	} `json:"refinement"`
	Items []struct {
		Query    string   `json:"query"`
		Synonyms []string `json:"synonyms"`
		Qty      float64  `json:"qty"`
		Unit     string   `json:"unit"`
		Role     string   `json:"role"`
		Domain   string   `json:"domain"`
		SkinType string   `json:"skin_type"`

		// Fragrance is the family of smell asked for, and it is empty for
		// everything that is not perfume. Same shape and same reason as
		// skin_type: the wish is about the buyer, the query is about the shelf.
		Fragrance string `json:"fragrance"`

		// Brand is the maker the buyer named, verbatim, or "".
		Brand string `json:"brand"`

		// For is which of several people this position is for, and empty
		// whenever the list is for one. Free text rather than an enum: the
		// people a shop buys for are not a closed set, and what the model
		// writes is checked against the buyer's own words afterwards.
		For string `json:"for"`

		// ProductRef is a product id, as a string, and empty for almost every
		// position. Structured outputs require every property to be present,
		// and a number has no way to say "not stated" that is not also a
		// plausible id — "" is unambiguous.
		ProductRef string `json:"product_ref"`
	} `json:"items"`
}

// productRef reads the id the model pinned a position to.
//
// Anything that is not a positive whole number is nothing: the field is a
// string so the model has an unambiguous way to say "not stated", and a model
// that answers "не знаю" must leave the position unpinned rather than pinned to
// garbage. Whether the id names a real product is not decided here — that is
// the catalogue's answer, and the assembly asks it.
func productRef(raw string) int64 {
	id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

// skinType keeps only the five values the catalogue records, so a model that
// invents a sixth ("проблемная") sorts by nothing rather than by garbage.
func skinType(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "oily", "dry", "combination", "normal", "sensitive":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return ""
	}
}

func planSchema(codes []string) any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"goal": map[string]any{"type": "string"},
			"note": map[string]any{"type": "string"},
			// What the buyer said they would spend on the whole list, in
			// сомони, or 0 — which is what almost every plan carries.
			"budget": map[string]any{"type": "number"},
			"source": map[string]any{
				"type": "string",
				"enum": codes,
			},
			"refinement": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"question": map[string]any{"type": "string"},
					"options": map[string]any{
						"type":  "array",
						"items": map[string]any{"type": "string"},
					},
				},
				"required":             []string{"question", "options"},
				"additionalProperties": false,
			},
			"items": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"query":    map[string]any{"type": "string"},
						"synonyms": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"qty":      map[string]any{"type": "number"},
						"unit":     map[string]any{"type": "string"},
						"role": map[string]any{
							"type": "string",
							"enum": []string{string(dto.RoleCore), string(dto.RoleOptional)},
						},
						"domain": map[string]any{
							"type": "string",
							"enum": dto.Domains,
						},
						// "" is a member of the enum rather than an optional
						// field: structured outputs require every property to
						// be listed in "required", so the model needs a way to
						// say "not stated" that is still a valid value.
						"skin_type": map[string]any{
							"type": "string",
							"enum": []string{"", "oily", "dry", "combination", "normal", "sensitive"},
						},
						// The fragrance family, or "" — everything that is not
						// perfume. Built from the same list the shop records in
						// products.fragrance_family, so a family the model can
						// name is a family a product can carry.
						"fragrance": map[string]any{
							"type": "string",
							"enum": append([]string{""}, dto.Fragrances...),
						},
						// Which of several people this position is for, or ""
						// — which is what a list for one person carries on
						// every line. See the НЕСКОЛЬКО ПОЛУЧАТЕЛЕЙ section.
						"for": map[string]any{"type": "string"},
						// The brand the buyer asked for, as they wrote it, or
						// "". See the brand section of the prompt.
						"brand": map[string]any{"type": "string"},
						// The id of a product the assistant has already named,
						// or "" — which is what almost every position carries.
						// See the product_ref section of the prompt.
						"product_ref": map[string]any{"type": "string"},
					},
					"required": []string{"query", "synonyms", "qty", "unit", "role", "domain",
						"skin_type", "fragrance", "for", "brand", "product_ref"},
					"additionalProperties": false,
				},
			},
		},
		"required":             []string{"goal", "note", "source", "budget", "refinement", "items"},
		"additionalProperties": false,
	}
}

func (o *OpenAI) Plan(ctx context.Context, messages []dto.Message, source dto.Source) (*Plan, error) {
	// The model may only choose among shops that are live right now, and the
	// schema enum is built from the same list the prompt describes.
	candidates := o.candidates(source)
	if len(candidates) == 0 {
		return nil, fmt.Errorf("no live sources to search")
	}

	var plan modelPlan
	err := o.client.Complete(
		ctx,
		o.buildMessages(ctx, messages, candidates),
		"shopping_plan",
		planSchema(codesOf(candidates)),
		&plan,
	)
	if err != nil {
		return nil, err
	}

	said := userSaid(messages)
	out := o.toPlan(plan, said, source)

	// Which of the two wordings every removal below is explained in. The note
	// is the one part of the turn the buyer reads, and a Russian paragraph
	// appended to a Tajik answer undoes the language rule the prompt states.
	tajik := writtenInTajik(said)

	// The same position twice is never a list of two things.
	//
	// "Пару шампуней" produced items ["шампунь", "шампунь"] — two rows a buyer
	// cannot tell apart, priced twice. Wanting a choice between options is not
	// wanting two bottles, and when it genuinely is (two lipsticks in
	// different shades) the queries differ.
	kept, told := dropDuplicateQueries(out.Items, tajik)
	if told != "" {
		o.log.Info("dropped repeated positions from the plan",
			zap.Int("was", len(out.Items)), zap.Int("now", len(kept)))
		out.Note = appendNote(out.Note, told)
	}
	out.Items = kept

	// The prompt forbids categories and the model writes them anyway. Anything
	// that names a shelf rather than a product is removed here, so it never
	// reaches the catalogue and comes back as an arbitrary pick.
	kept, told = dropCategories(ctx, o.vocab, o.log, out.Items, tajik)
	if told != "" {
		out.Note = appendNote(out.Note, told)
	}
	out.Items = kept

	// A shade guessed for somebody nobody has seen. The prompt forbids this
	// too, and forbade it while the assistant was putting помада, тушь and
	// тональный крем in a basket for someone's mother — see gift.go.
	//
	// Last of the three, deliberately: it reads the list that survives the
	// other two, so a tinted position dressed up as a shelf is already gone
	// and cannot be counted twice.
	if kept, told := dropGiftShades(out.Items, out.Goal, userSaid(messages)); told != "" {
		o.log.Info("dropped tinted positions from a gift",
			zap.Int("was", len(out.Items)),
			zap.Int("now", len(kept)),
			zap.String("goal", out.Goal),
		)
		out.Items = kept
		out.Note = appendNote(out.Note, told)
	}

	// The sum the buyer typed, read from the whole conversation rather than
	// from the six messages the model was shown. See budget.go: three questions
	// about a gift push the request itself out of the window, and the money was
	// in the request. The model's own answer stands when nothing was found in
	// digits — «тысячи на три» is a budget no pattern will read.
	if said := budgetSaid(messages); said > 0 && said != out.Budget {
		o.log.Info("budget read from the buyer's own words",
			zap.Float64("model", out.Budget), zap.Float64("said", said))
		out.Budget = said
	}

	// A list headed with the name of somebody the buyer never mentioned. See
	// recipient.go: the model reaches for the recipient it read in the prompt's
	// examples, and the buyer's own word is right there in the message.
	//
	// Nothing is added to the note. Every filter above removes a position and
	// therefore owes the buyer a sentence; this one changes a label into the
	// one they wrote themselves, and explaining it would be the assistant
	// discussing its own examples.
	if renamed, fixed := fixGoalRecipient(out.Goal, messages); fixed {
		o.log.Info("goal renamed to the recipient the buyer named",
			zap.String("was", out.Goal), zap.String("now", renamed))
		out.Goal = renamed
	}

	// Who each position is for, checked against the buyer's own words. A list
	// for two people has to say which half is whose before anything downstream
	// can split a budget between them — and a name nobody said would claim a
	// share of that budget for a stranger. See recipient.go.
	if items, fixed := fixItemRecipients(out.Items, messages); fixed {
		o.log.Info("position recipients corrected against the buyer's words")
		out.Items = items
	}

	// And the label names everybody the list turned out to serve, so the buyer
	// can see that the second half of their errand survived.
	if served := recipientsOf(out.Items); len(served) > 1 {
		if renamed, fixed := nameEveryRecipient(out.Goal, served, tajik); fixed {
			o.log.Info("goal widened to every recipient the list serves",
				zap.String("was", out.Goal), zap.String("now", renamed))
			out.Goal = renamed
		}
	}

	return out, nil
}

// appendNote adds a sentence of ours to the model's own note without gluing
// two sentences together.
//
// The model's note comes first: it is about what the buyer just asked for, and
// ours is a correction to it. Reversing them puts a refusal above the answer,
// which reads as the shop arguing before it has helped.
func appendNote(note, extra string) string {
	note = strings.TrimSpace(note)
	if note == "" {
		return extra
	}
	if !strings.HasSuffix(note, ".") && !strings.HasSuffix(note, "!") &&
		!strings.HasSuffix(note, "?") {
		note += "."
	}
	return note + " " + extra
}

// productTypes reads the shop's vocabulary, cached for the process.
//
// The list changes when a catalogue is re-enriched, which is rare and never
// mid-conversation; re-reading it on every planning call would put a query in
// front of every message for a value that is the same all day. A failure
// returns nothing and the prompt simply omits the section — worse planning,
// not a broken turn.
func (o *OpenAI) productTypes(ctx context.Context) []string {
	o.typesOnce.Do(func() {
		types, err := o.vocab.ProductTypes(ctx)
		if err != nil {
			o.log.Warn("planner: failed to read the type vocabulary", zap.Error(err))
			return
		}
		o.types = types
	})
	return o.types
}

// typePrices reads what those kinds cost, cached for the process on the same
// terms as the vocabulary itself.
//
// The bands move when the catalogue is re-priced, which — like re-enrichment —
// happens on a sync rather than mid-conversation. A failure omits the section
// and the planner goes back to choosing kinds blind, which is worse planning
// rather than a broken turn: exactly what it did before prices.go existed.
func (o *OpenAI) typePrices(ctx context.Context) []dto.TypePrice {
	o.pricesOnce.Do(func() {
		prices, err := o.vocab.TypePrices(ctx)
		if err != nil {
			o.log.Warn("planner: failed to read the price bands", zap.Error(err))
			return
		}
		o.prices = prices
	})
	return o.prices
}

// dropDuplicateQueries keeps the first of each repeated position, and says
// which ones it kept.
//
// The first is kept rather than merged into a larger quantity: the model
// writes a quantity per line, and two lines of "1 шт" mean it was thinking of
// one thing described twice, not two of it.
//
// Returns the sentence to add to the note, empty when nothing was removed. The
// note is the assistant's account of the list beside it, and a filter that
// edits the list without editing the account is how the two came to disagree:
// the model wrote about пару шампуней and one line was shown, with nothing
// saying why.
func dropDuplicateQueries(items []dto.SearchItem, tajik bool) ([]dto.SearchItem, string) {
	if len(items) < 2 {
		return items, ""
	}

	seen := make(map[string]struct{}, len(items))
	dropped := make([]string, 0, len(items))
	out := items[:0]
	for _, item := range items {
		key := strings.ToLower(strings.Join(strings.Fields(item.Query), " "))
		if _, dup := seen[key]; dup {
			dropped = append(dropped, item.Query)
			continue
		}
		seen[key] = struct{}{}
		out = append(out, item)
	}

	if len(dropped) == 0 {
		return out, ""
	}
	if tajik {
		return out, fmt.Sprintf(duplicateNoteTG, quoteAll(dropped))
	}
	return out, fmt.Sprintf(duplicateNoteRU, quoteAll(dropped))
}

// What the buyer is told when a repeated position was folded into one.
//
// Hashed into the plan fingerprint, like the gift note: it is cached with the
// entry it belongs to, so editing the wording has to reach somebody.
const duplicateNoteRU = "Повторы убрал: %s — эта позиция была в списке дважды, " +
	"оставил одну строку. Если нужно правда две штуки, напишите."

const duplicateNoteTG = "Такрорҳоро гирифтам — %s ду бор навишта шуда буд, як " +
	"сатр мондам. Агар ду дона лозим бошад, нависед."

// quoteAll renders the removed positions the way the note names them.
func quoteAll(queries []string) string {
	out := make([]string, 0, len(queries))
	for _, q := range queries {
		out = append(out, "«"+q+"»")
	}
	return strings.Join(out, ", ")
}

// candidates narrows the shops the model chooses from. A caller that already
// knows the shop pins it; otherwise every live shop is a candidate.
func (o *OpenAI) candidates(requested dto.Source) []source.Source {
	if requested != "" {
		if pinned, ok := o.catalog.ByCode(string(requested)); ok && pinned.IsLive() {
			return []source.Source{pinned}
		}
	}
	return o.catalog.Live()
}

func (o *OpenAI) buildMessages(
	ctx context.Context, messages []dto.Message, candidates []source.Source,
) []llm.Message {
	system := systemPrompt

	if types := o.productTypes(ctx); len(types) > 0 {
		system += "\n\n# ЧТО ПРОДАЁТ ЭТОТ МАГАЗИН\n\n" +
			"Полный список видов товара. query должен быть одним из них или " +
			"уточнением одного из них. Нет в списке — значит у нас этого нет, " +
			"и это ветка A: скажи прямо.\n\n" +
			strings.Join(types, ", ") + "."
	}

	system += pricesSection(o.typePrices(ctx))

	if len(candidates) == 1 {
		system += fmt.Sprintf("\n\nИщи только в магазине: %s", candidates[0].Code)
	} else {
		system += "\n\nМагазины, среди которых нужно выбрать один:\n" + describe(candidates)
	}

	conversation, notes := splitContext(messages)

	// Only the tail of the conversation is sent. Older turns push the model
	// towards merging finished tasks into the new one, and the new request is
	// what it has to serve.
	if len(conversation) > contextMessages {
		conversation = conversation[len(conversation)-contextMessages:]
	}

	out := make([]llm.Message, 0, len(conversation)+len(notes)+1)
	out = append(out, llm.Message{Role: llm.RoleSystem, Content: system})
	for _, m := range conversation {
		out = append(out, llm.Message{Role: llm.Role(m.Role), Content: m.Content})
	}

	// Service context goes in after the cut, never through it. Left in the
	// slice it would be one of the six and the first thing dropped as the chat
	// grows — that is, missing on exactly the long conversations where the
	// buyer is amending a list they built ten turns ago. It is also sent as a
	// system message rather than as a turn, because it is the service
	// speaking: a description of the buyer's own list, phrased as if the buyer
	// had typed it, is a sentence they never said.
	for _, note := range notes {
		out = append(out, llm.Message{Role: llm.RoleSystem, Content: note})
	}
	return out
}

// splitContext separates the conversation from the service context travelling
// alongside it.
//
// The context rides in the message slice so that every Planner in the chain —
// cache, fallback, rate limit — carries it without knowing it exists. Only the
// one implementation that talks to a model has to understand it, and that is
// here.
func splitContext(messages []dto.Message) ([]dto.Message, []string) {
	conversation := make([]dto.Message, 0, len(messages))
	var notes []string

	for _, m := range messages {
		if m.Role == dto.RoleContext {
			if text := strings.TrimSpace(m.Content); text != "" {
				notes = append(notes, text)
			}
			continue
		}
		conversation = append(conversation, m)
	}
	return conversation, notes
}

// said is every word the buyer has contributed to this conversation. It is
// used only to tell an unanswered question from one already answered.
func (o *OpenAI) toPlan(plan modelPlan, said string, requested dto.Source) *Plan {
	planSource := dto.Source(plan.Source)
	if requested != "" {
		planSource = requested
	}
	if chosen, ok := resolve(o.catalog, planSource); ok {
		planSource = dto.Source(chosen.Code)
	}

	items := make([]dto.SearchItem, 0, len(plan.Items))
	for _, it := range plan.Items {
		query := strings.TrimSpace(it.Query)
		if query == "" {
			continue
		}

		synonyms := make([]string, 0, maxSynonyms)
		for _, syn := range it.Synonyms {
			syn = strings.TrimSpace(syn)
			if syn == "" || strings.EqualFold(syn, query) {
				continue
			}
			synonyms = append(synonyms, syn)
			if len(synonyms) == maxSynonyms {
				break
			}
		}

		qty, unit := sanitiseQuantity(it.Qty, strings.TrimSpace(it.Unit))

		items = append(items, dto.SearchItem{
			Query:      query,
			Synonyms:   synonyms,
			Qty:        qty,
			Unit:       unit,
			Role:       dto.ItemRole(it.Role).OrCore(),
			Domain:     dto.NormaliseDomain(it.Domain),
			SkinType:   skinType(it.SkinType),
			Fragrance:  dto.NormaliseFragrance(it.Fragrance),
			Brand:      strings.TrimSpace(it.Brand),
			For:        normaliseRecipient(it.For),
			ProductRef: productRef(it.ProductRef),
		})

		if len(items) == maxItems {
			break
		}
	}

	refinement, dropped := refinementFor(plan, said, items)

	// A discarded question leaves no trace anywhere else: the buyer just never
	// gets asked, and from the outside that is indistinguishable from a model
	// that had nothing to ask. This line is the difference between the two.
	if refinement == nil && dropped != "" {
		o.log.Info("follow-up question dropped",
			zap.String("reason", dropped),
			zap.String("question", strings.TrimSpace(plan.Refinement.Question)),
		)
	}

	return &Plan{
		Goal:       strings.TrimSpace(plan.Goal),
		Note:       strings.TrimSpace(plan.Note),
		Budget:     sanitiseBudget(plan.Budget),
		Source:     planSource,
		Items:      items,
		Refinement: refinement,
		Origin:     OriginModel,
	}
}

// maxBudget is the largest sum read as a budget.
//
// Not a limit on what anybody may spend: it is the line between a price and a
// typo. A budget only ever narrows the choice, so a number too large changes
// nothing anyway — but a model that answers 1e9 for «за 100 сомони» should
// leave the picking alone rather than quietly cap it at a fortune.
const maxBudget = 1_000_000

// sanitiseBudget keeps only a sum that can be spent in a shop.
//
// Zero for everything else, which means "not stated" — the value that leaves
// every pick exactly as it was. A negative budget, a NaN and a fortune are all
// the same kind of answer: not a sum the buyer said out loud.
func sanitiseBudget(budget float64) float64 {
	if math.IsNaN(budget) || math.IsInf(budget, 0) || budget <= 0 || budget > maxBudget {
		return 0
	}
	return budget
}

// headcountStated spots a number of people already in the request — digits,
// the usual Russian collective forms, or someone saying they travel alone.
var headcountStated = regexp.MustCompile(
	`(?i)\d|(дво|тро|четвер|пятер|шестер|семер|восьмер|девятер|десятер)(е|их|ых)` +
		`|один|одна|одного|одному|вдво[её]м|втро[её]м|семь[ёе]й`,
)

// headcountQuestion spots a follow-up that is asking how many people.
var headcountQuestion = regexp.MustCompile(`(?i)человек|людей|персон|порци|едок`)

// durationStated spots a length of stay the buyer has already given.
var durationStated = regexp.MustCompile(
	`(?i)\d+\s*(дн|дня|дней|недел|мес)|выходн|недел|месяц|полмесяца|сутк`,
)

// durationQuestion spots a follow-up asking how long the trip is. It is the
// head count of a packing list: without it the amount of water and food is
// guessed, which is how "еду в РФ" came back asking for five litres.
var durationQuestion = regexp.MustCompile(`(?i)надолго|как долго|сколько дней|срок|на сколько`)

// asks reports what a follow-up is really about.
//
// The question's wording is not enough to tell. Asked for a week's trip, the
// model produced "Сколько воды взять?" and offered "На выходные / На неделю /
// На две недели" — a duration question wearing a different sentence. What the
// buyer is being asked to choose between is the honest signal, so the options
// are read as well as the question.
func asks(r *Refinement, question, answer *regexp.Regexp) bool {
	if question.MatchString(r.Question) {
		return true
	}
	return slices.ContainsFunc(r.Options, answer.MatchString)
}

// refinementFor drops a question the buyer has already answered.
//
// The instruction not to re-ask is in the prompt, and the model breaks it: ask
// for "плов на 3 человека" and it still offers "на 2 / на 4 / на 6 / на 10".
// Whether a stated number counts as stated is our rule, so it is enforced here
// rather than requested politely.
// refinementFor decides whether the model's follow-up is worth asking, and
// says why when it is not.
//
// The reason is returned rather than swallowed because dropping a question is
// invisible from the outside: the buyer simply never sees one, and "почему он
// не спрашивает вообще" cannot be answered from the outside at all. It is the
// only place that knows.
func refinementFor(
	plan modelPlan,
	said string,
	items []dto.SearchItem,
) (*Refinement, string) {
	proposed := toRefinement(plan)
	if proposed == nil {
		return nil, "модель не предложила вопроса"
	}

	// How long the trip is drives the amounts the same way the head count does
	// for a dish, and it is re-asked just as eagerly.
	if asks(proposed, durationQuestion, durationStated) {
		if durationStated.MatchString(said) {
			return nil, "срок уже назван"
		}
		proposed.Rescales = true
		return proposed, ""
	}

	if !asks(proposed, headcountQuestion, headcountStated) {
		// Neither of the two rescaling subjects, so it is one of the ordinary
		// ones — or it is off the list entirely and gets dropped. Dropping
		// fails towards showing the buyer their list, which is the safe
		// direction: the worst case is a default the buyer then corrects,
		// against a question they cannot answer and cannot skip past.
		if !onAllowedTopic(proposed) {
			return nil, "тема не из белого списка"
		}
		return proposed, ""
	}

	// Already answered in the request.
	if headcountStated.MatchString(said) {
		return nil, "число людей уже названо"
	}

	// How many people only changes a list that is measured out per person.
	// A school kit is counted in pieces for one child, and asking how many
	// people it is for is noise whatever the model thinks.
	//
	// An empty list proves nothing either way, and dropping the question over
	// it is worse than asking: the model returns no items precisely on the
	// turns where it decided to ask first, so the two rules together answered
	// "собери всё для плова" with neither a list nor a question — the one
	// outcome a turn must never have.
	if len(items) > 0 && !scalesWithPeople(items) {
		return nil, "список не измеряется на человека"
	}

	proposed.Rescales = true
	return proposed, ""
}

// allowedTopics is everything a follow-up may be about.
//
// The prompt lists the same topics, and a list in a prompt is a request. There
// is already a defect in this file's history that says so plainly — the model
// kept offering "на 2 / на 4 / на 6" after being told "на 3 человека", and the
// fix was not a firmer sentence but refinementFor. So the boundary is checked
// here, where it can be relied on.
//
// The topics share one property: the buyer knows the answer and the answer
// changes the list. Sort, brand, fat content, flavour and pack size have
// neither — this assistant is forbidden from naming specific products because
// it does not know the shelves, and the buyer standing in a chat window does
// not know them either. A question neither side can use still costs one of the
// five, which is why an off-topic question is dropped rather than merely
// discouraged.
var allowedTopics = []*regexp.Regexp{
	// Skin, in the buyer's own words. The most important question here and the
	// one that was being thrown away: without it every recommendation is a
	// guess dressed as advice, and a cleanser for oily skin sold to someone
	// whose face already stings is a bad afternoon.
	//
	// Note what this matches and what it must not become. These are the words
	// a person uses about themselves; the assistant repeats them back and does
	// not convert them into a condition.
	regexp.MustCompile(`(?i)кож[аеиуы]|тип кожи|сух|жирн|комбинирован|чувствительн|нормальн`),

	// What the person wants dealt with, again as they phrase it.
	regexp.MustCompile(`(?i)высыпан|прыщ|акне|воспален|постакне|покрасн|раздражен` +
		`|шелуш|стягив|обезвож|пигмент|пятн|морщин|упругост|тускл|пор[ыа]|чёрные точки`),

	// Ingredients to keep away from, and what has reacted before. A statement
	// by the person, binding on us — not a diagnosis by us.
	regexp.MustCompile(`(?i)аллерг|непереносим|реакци|избега|не подход|раздража` +
		`|компонент|состав|беремен|кормящ`),

	// What a gift's recipient is into. Without this, "подарок маме" had no
	// question the code would carry, and the assistant either asked something
	// absurd or said nothing at all.
	regexp.MustCompile(`(?i)ближе|нравится|интересу|пользуется` +
		`|уход|парфюм|декоративн|космети`),

	// Fragrance families — the only useful way to narrow perfume without
	// smelling it.
	regexp.MustCompile(`(?i)аромат|запах|цитрус|цветочн|древесн|восточн|свеж|фужерн|сладк|пудров`),

	// Shade. The assistant will not guess one, but it still has to know what
	// is being looked for before it says so.
	regexp.MustCompile(`(?i)оттенок|оттенк|подтон|тон[ае]?\b|светл|тёмн|темн|нюд|матов|глянц`),

	// Age, and who it is for.
	regexp.MustCompile(`(?i)возраст|сколько лет|взросл|реб[ёе]н|детск|детей|детям|подрост`),

	// Who it is for, spelled out rather than anchored on "пол", which opens
	// "полка", "получить" and "половина" just as readily. A word boundary
	// would settle it in most languages; in RE2 it is defined on ASCII word
	// characters, and every word here is Cyrillic.
	regexp.MustCompile(`(?i)мужчин|женщин|мальчик|девоч|парн|девуш|мужск|женск|для кого|кому`),

	// Budget.
	regexp.MustCompile(`(?i)бюджет|цен[аеуы]|стоимост|подешевле|подороже|сколько готов|эконом|премиум`),

	// How long, for travel and for gift-buying that has a date.
	regexp.MustCompile(`(?i)надолго|как долго|сколько дней|срок|на сколько|дн[ея]|недел|месяц`),

	// How many, for gifts.
	regexp.MustCompile(`(?i)человек|людей|персон|скольким|гост`),

	// What the buyer already owns — the question that stops a routine being
	// sold to someone who has four of it.
	regexp.MustCompile(`(?i)уже есть|есть ли|пользуетесь|имеется|нужно ли покупать|докупать`),

	// The same topics in Tajik.
	//
	// The prompt now answers in the language it was written to, and this list
	// was every one of those topics spelled in Russian. So the first Tajik
	// question the model composed — "Барои кӣ тӯҳфа мехоҳед?" — matched nothing
	// here, was dropped as off-topic, and the buyer got a basket instead of the
	// question that was supposed to gate it. Mirroring the language without
	// mirroring the whitelist would have silently turned the whole
	// clarifying-question policy off for half the shop's customers.
	//
	// Kept as one block per subject rather than merged into the patterns above,
	// so the Russian rules stay readable and a change to one language cannot
	// quietly alter the other.
	//
	// Skin and how it behaves: пӯст, хушк (dry), равған/чарб (oily), ҳассос
	// (sensitive), омехта (combination).
	regexp.MustCompile(`(?i)пӯст|пуст[иа]|хушк|равған|чарб|ҳассос|омехта|навъи`),

	// What is bothering them: доғ (spot), сурх (red), нохунак/донача (rash),
	// пӯст рехтан (peeling), чин (wrinkle).
	regexp.MustCompile(`(?i)доғ|сурх|донача|нохунак|чин[ҳи]|пир|тароват`),

	// Ingredients to avoid and reactions. "аллерг" is already matched by the
	// Russian pattern above and is spelled the same way.
	regexp.MustCompile(`(?i)нодуруст|номувофиқ|ҳомила|шир[ди]|таркиб|канораҷӯ`),

	// What a gift's recipient is into, and the word for gift itself.
	regexp.MustCompile(`(?i)тӯҳфа|туҳфа|тухфа|совға|маъқул|писанд|истифода|нигоҳубин|ороишӣ`),

	// Fragrance.
	regexp.MustCompile(`(?i)атр|бӯй|бӯи|гул[иҳ]|мева|ширин|тоза`),

	// Shade and tone.
	regexp.MustCompile(`(?i)ранг|тобиш|равшан|торик`),

	// Age, and who it is for. "барои кӣ" is the Tajik "для кого".
	//
	// "чанд сол" is written solid as often as it is spaced — the first Tajik
	// question the model actually produced was "Модаратон чандсолаанд?", which
	// a pattern expecting the space misses entirely. The question would then
	// have been dropped as off-topic and the buyer asked nothing at all, which
	// is the exact failure this whole block exists to prevent, one language
	// over. So the stem is matched without the space as well.
	regexp.MustCompile(`(?i)син[ну]|чанд ?сол|сола|калонсол|кӯдак|кудак|бача|наврас|барои кӣ|барои ки`),

	// Who it is for, by gender — asked only when the recipient was named by a
	// word that hides it, exactly as in Russian.
	regexp.MustCompile(`(?i)мард|занон|духтар|писар|бону`),

	// Budget: буҷа/буҷет, нарх (price), арзон (cheap), қиммат (expensive).
	regexp.MustCompile(`(?i)буҷ|нарх|арзон|қиммат|киммат|маблағ|сомонӣ`),

	// How long, and how many.
	regexp.MustCompile(`(?i)чанд рӯз|муддат|ҳафта|моҳ|чанд нафар|нафар|меҳмон`),
}

// bannedTopics are the questions the prompt forbids and the model asks anyway.
//
// A whitelist alone is not enough, and widening one is how this got through:
// "Что маме ближе — уход или парфюм?" and "Гель, пенка или мицеллярная вода?"
// share the word "предпочитаете", so the pattern that admitted the first
// admitted the second. The first narrows the search. The second asks the buyer
// to choose a form factor out of a catalogue neither of us has memorised, and
// whichever they pick, the shop may not stock it.
//
// Checked before the whitelist, because these are refusals rather than
// omissions.
var bannedTopics = []*regexp.Regexp{
	// Form, brand, size — the prompt says never, and means it.
	regexp.MustCompile(`(?i)гель.*пенк|пенк.*гель|мицелляр.*вод.*или|форм[ае] выпуска` +
		`|как[ойая][ ,].*(текстур|консистенц)|текстур[ауы]|консистенц`),
	regexp.MustCompile(`(?i)марк[аиуе]|бренд|производител|фирм[аыу]`),
	// «Духи или парфюмерная вода?» is the perfume counter's version of «гель
	// или пенка»: a form factor, asked of somebody who has just said what they
	// want to smell like. It arrived immediately after «Свежий» in QA, one
	// question after the one that mattered, and the answer to it changes
	// nothing — every bottle on this shelf is парфюмерная вода whatever the
	// buyer calls it.
	regexp.MustCompile(`(?i)(духи|парфюм\w*)\s*(или|либо)\s*(парфюм|туалетн|духи)` +
		`|туалетн\w*\s+вод\w*\s*(или|либо)`),
	regexp.MustCompile(`(?i)объ[ёе]м упаковки|какой объ[ёе]м|сколько миллилитр|сколько мл`),
	// A concentration the buyer cannot know without the box in their hand.
	regexp.MustCompile(`(?i)концентрац|сколько процент|какой процент`),
}

func onBannedTopic(r *Refinement) bool {
	for _, topic := range bannedTopics {
		if topic.MatchString(r.Question) {
			return true
		}
	}
	return false
}

// onAllowedTopic reads the options as well as the question, for the reason
// asks() already documents: the model dresses one subject in another
// sentence, and what the buyer is offered to choose between is the honest
// signal.
func onAllowedTopic(r *Refinement) bool {
	if onBannedTopic(r) {
		return false
	}
	for _, topic := range allowedTopics {
		if topic.MatchString(r.Question) {
			return true
		}
		if slices.ContainsFunc(r.Options, topic.MatchString) {
			return true
		}
	}
	return false
}

// scalesWithPeople reports whether answering "how many people" would change
// the quantities.
//
// It used to test for weight and volume, which is what a cooking list looks
// like. Cosmetics are counted in pieces, so that test was always false here
// and the rescale never fired — which mattered for the one task in this shop
// that does scale with a head count: buying the same gift for several people.
func scalesWithPeople(items []dto.SearchItem) bool {
	for _, item := range items {
		switch item.Unit {
		case "шт", "уп":
			return true
		}
	}
	return false
}

// toRefinement keeps any question that was actually asked.
//
// It used to require at least two options, on the reasoning that a question
// with nothing to tap is noise. That was true when the question was offered
// beside a finished list: there was nothing to answer, so a question without
// buttons was decoration. It stopped being true when the question started
// replacing the list — the composer is open, the buyer is expected to reply,
// and typing "ребёнку, 7 лет" is a better answer than any two chips.
//
// Meanwhile the rule was silently costing the most important question this
// assistant asks. "Простыл, нужны лекарства от температуры" made the model ask
// "Для взрослого или для ребёнка?" and offer no options, so the question was
// thrown away and the buyer got adult paracetamol doses with nobody having
// asked who would take them.
func toRefinement(plan modelPlan) *Refinement {
	question := strings.TrimSpace(plan.Refinement.Question)
	if question == "" {
		return nil
	}

	options := make([]string, 0, len(plan.Refinement.Options))
	for _, opt := range plan.Refinement.Options {
		if opt = strings.TrimSpace(opt); opt != "" {
			options = append(options, opt)
		}
	}

	// A single option is not a choice — it is the answer, pre-picked. Offering
	// it as the only thing to tap invites agreement with something the buyer
	// never considered, so the chips are dropped and the question is asked
	// plainly.
	if len(options) == 1 {
		options = options[:0]
	}

	return &Refinement{Question: question, Options: options}
}

var minQuantity = map[string]float64{
	"шт":  1,
	"уп":  1,
	"таб": 1,
	"г":   10,
	"мл":  50,
	"кг":  0.05,
	"л":   0.1,
}

// unitAliases folds the spellings the model actually produces onto the six
// units the rest of the system understands. Without this, "гр" or "штук" slip
// through unrecognised and skip both the minimum-quantity check and the pack
// arithmetic — which is how "лук, 1 г" reached a shopping list.
var unitAliases = map[string]string{
	"г": "г", "гр": "г", "грамм": "г", "граммов": "г", "грамма": "г",
	"кг": "кг", "килограмм": "кг", "килограмма": "кг", "килограммов": "кг",
	"мл": "мл", "миллилитр": "мл", "миллилитров": "мл",
	"л": "л", "литр": "л", "литра": "л", "литров": "л",
	"шт": "шт", "шт.": "шт", "штук": "шт", "штука": "шт", "штуки": "шт", "штуки́": "шт",
	"уп": "уп", "уп.": "уп", "упаковка": "уп", "упаковки": "уп", "упаковок": "уп",

	// Tablets count separately from pieces, because "10 шт" of a medicine
	// cannot be read: ten tablets, or ten boxes? A buyer asked exactly that,
	// and until then the basket had been answering it the expensive way.
	"таб": "таб", "таб.": "таб", "табл": "таб", "табл.": "таб",
	"таблетка": "таб", "таблетки": "таб", "таблеток": "таб",
	"капсула": "таб", "капсулы": "таб", "капсул": "таб",
	"драже": "таб", "пакетик": "таб", "пакетиков": "таб", "саше": "таб",
}

func normaliseUnit(unit string) string {
	trimmed := strings.ToLower(strings.TrimSpace(unit))
	if canonical, ok := unitAliases[trimmed]; ok {
		return canonical
	}
	return unit
}

func sanitiseQuantity(qty float64, unit string) (float64, string) {
	unit = normaliseUnit(unit)

	// The model sometimes returns no amount at all. Substituting one — one
	// gram of onion, one litre of oil — invents a number that was never
	// computed and states it with a straight face. Zero means "not said", and
	// the list simply shows no amount for that position.
	if qty <= 0 {
		return 0, unit
	}

	smallest, known := minQuantity[unit]
	if !known {
		return qty, unit
	}

	if qty < smallest {
		return smallest, unit
	}

	if unit == "шт" || unit == "уп" || unit == "таб" {
		return float64(int(qty + 0.5)), unit
	}

	return qty, unit
}

var _ Planner = (*OpenAI)(nil)
