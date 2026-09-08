-- name: GetDraftCart :one
SELECT id, session_id, user_id, status, confirmed_at, created_at, updated_at
FROM carts
WHERE session_id = @session_id::bigint AND status = 'draft';

-- name: GetLatestCart :one
SELECT id, session_id, user_id, status, confirmed_at, created_at, updated_at
FROM carts
WHERE session_id = @session_id::bigint
ORDER BY created_at DESC
LIMIT 1;

-- name: CreateCart :one
INSERT INTO carts (session_id, user_id)
VALUES (@session_id::bigint, @user_id::bigint)
RETURNING id, session_id, user_id, status, confirmed_at, created_at, updated_at;

-- name: ClearCartItems :exec
DELETE FROM cart_items
WHERE cart_id = (
    SELECT id FROM carts
    WHERE session_id = @session_id::bigint
      AND user_id = @user_id::bigint
      AND status = 'draft'
);

-- name: NextCartPosition :one
SELECT COALESCE(max(position) + 1, 0)::int AS next
FROM cart_items
WHERE cart_id = @cart_id::bigint;

-- name: AddCartItem :one
INSERT INTO cart_items (
    cart_id, goal_id, source_id, query, requested_qty, requested_unit,
    role, options, position, skin_type, fragrance
)
VALUES (
    @cart_id::bigint,
    @goal_id::bigint,
    @source_id::smallint,
    @query::text,
    @requested_qty::numeric,
    @requested_unit::text,
    @role::item_role,
    @options::jsonb,
    @position::int,
    -- Empty means "not stated", which must reach the column as NULL rather
    -- than as an empty string that no skin_types array will ever contain.
    nullif(@skin_type::text, ''),
    -- Same again for the smell: '' is "the buyer never said", and no product's
    -- fragrance_family is the empty string.
    nullif(@fragrance::text, '')
)
RETURNING id;

-- name: SelectProduct :exec
INSERT INTO cart_item_products (item_id, product_id, price, qty)
VALUES (@item_id::bigint, @product_id::bigint, @price::numeric, @qty::int)
ON CONFLICT (item_id, product_id) DO UPDATE
SET qty = EXCLUDED.qty;

-- name: DeselectProduct :execrows
DELETE FROM cart_item_products
WHERE item_id = @item_id::bigint AND product_id = @product_id::bigint;

-- name: UpdateCartItemQty :exec
-- The amount a position asks for, changed in place.
--
-- «Добавь ещё три таких» about something already in the list is not a new
-- position: the buyer wants the one they have to say four. Writing a second
-- row for it would put the same bottle in the basket twice, and skipping it —
-- which is what the dedupe did — left the list saying one.
UPDATE cart_items
SET requested_qty  = @requested_qty::numeric,
    requested_unit = @requested_unit::text
WHERE id = @id::bigint;

-- name: UpdateSelectionQty :exec
UPDATE cart_item_products
SET qty = @qty::int
WHERE item_id = @item_id::bigint AND product_id = @product_id::bigint;

-- name: CountSelections :one
SELECT count(*) FROM cart_item_products WHERE item_id = @item_id::bigint;

-- name: ListCartItems :many
SELECT id, goal_id, source_id, query, requested_qty, requested_unit,
       role, excluded, options, position, skin_type, fragrance
FROM cart_items
WHERE cart_id = @cart_id::bigint
ORDER BY position, id;

-- name: ListCartSelections :many
SELECT
    sel.item_id,
    sel.product_id,
    sel.price,
    sel.qty,
    p.ext_id,
    p.name,
    p.stock,
    (p.id IS NULL OR p.deleted_at IS NOT NULL)::bool AS product_gone
FROM cart_item_products sel
JOIN cart_items i ON i.id = sel.item_id
LEFT JOIN products p ON p.id = sel.product_id
WHERE i.cart_id = @cart_id::bigint
ORDER BY sel.item_id, sel.id;

-- name: GetCartItem :one
SELECT
    i.id,
    i.cart_id,
    i.query,
    i.options,
    c.status,
    c.session_id
FROM cart_items i
JOIN carts c ON c.id = i.cart_id
WHERE i.id = @id::bigint AND c.user_id = @user_id::bigint;

-- name: DeleteCartItem :exec
DELETE FROM cart_items WHERE id = @id::bigint;

-- name: ConfirmCart :one
UPDATE carts
SET status       = 'confirmed',
    confirmed_at = now(),
    updated_at   = now()
WHERE id = @id::bigint AND user_id = @user_id::bigint AND status = 'draft'
RETURNING id, session_id, user_id, status, confirmed_at, created_at, updated_at;

-- name: TouchCart :exec
UPDATE carts SET updated_at = now() WHERE id = @id::bigint;

-- name: GetProduct :one
-- One product, at the price it would actually be sold for.
--
-- The discount is applied here and not only in the candidate lists, because
-- this is the row that becomes a line in a basket: picking a product by id —
-- from a card, or as a replacement from another shop — writes this price into
-- cart_item_products and it is what the buyer is charged. A markdown visible
-- on the card and absent from the till is the one way this feature could
-- become dishonest.
SELECT p.id, p.source, p.ext_id, p.name,
       (p.price * (100 - COALESCE(md.discount_pct, 0)::numeric) / 100)::numeric(12,2) AS price,
       p.price AS list_price,
       COALESCE(md.discount_pct, 0)::smallint AS discount_pct,
       md.ends_on AS discount_until,
       p.stock, p.is_rx,
       p.image_url, p.image_alt, p.brand, p.volume_ml, p.actives, p.spf
FROM products p
LEFT JOIN product_markdowns md ON md.product_id = p.id
WHERE p.id = @id::bigint AND p.deleted_at IS NULL;

-- name: PriceCandidates :many
-- Which products in this shop can answer one position of a list.
--
-- Two things may answer it, and only two. The request, read strictly, names
-- the product: every word of "молотый перец" is in the name. Or the shop
-- itself put the product in the group that was asked for, because a person
-- tagged it that way.
--
-- Nothing else counts. The query used to match on the phrase's head word — the
-- last noun — and loosen to any single word when that head was absent from the
-- shop. Both steps handed the request to a word that was never the point:
-- "горчичный порошок" matched every washing powder because the head "порошок"
-- is stocked and the modifier was never consulted, and "детская присыпка"
-- matched fourteen bottles of baby shampoo because "детская" alone was allowed
-- to carry it. A ladder that keeps loosening until something matches will
-- always find something.
--
-- Loosening still happens, but only inside a curated group. "растительное
-- масло" matches no name in this shop at all — the shelf says "Масло
-- подсолнечное" — so without the concept the position would be unanswerable;
-- and "куриное мясо" needs the word "куриное" to pick the chicken out of the
-- meat, because nothing is called "мясо" either. Inside a group the shop
-- defined, the group is already the right one, so a single word may choose
-- within it. Outside one, it may not.
--
-- @terms is what names are matched against: the request plus the other names
-- the same product goes by. @concept_terms is what the shop's vocabulary is
-- looked up by, and it is only ever the request — a synonym is another name
-- for one product, and when the model breaks that rule and offers a category
-- ("хлеб" — "снеки"), letting it reach the concepts answered a request for
-- bread with a cereal bar. The request's head word is looked up as well, which
-- is what lets "куриное мясо" find the "мясо" concept.
WITH terms AS (
    SELECT lower(btrim(t)) AS term
    FROM unnest(@terms::text[]) AS t
    WHERE btrim(t) <> ''
),
words AS (
    SELECT lower(btrim(w)) AS word
    FROM terms,
         regexp_split_to_table(term, '\s+') AS w
    WHERE btrim(w) <> ''
),
-- plainto_tsquery ANDs the words of a phrase, so a term used whole is already
-- the strict reading of it.
strict AS (
    SELECT string_agg(DISTINCT plainto_tsquery('russian', term)::text, ' | ')::tsquery AS q
    FROM terms
    WHERE plainto_tsquery('russian', term)::text <> ''
),
loose AS (
    SELECT string_agg(DISTINCT plainto_tsquery('russian', word)::text, ' | ')::tsquery AS q
    FROM words
    WHERE plainto_tsquery('russian', word)::text <> ''
),
asked AS (
    SELECT lower(btrim(t)) AS term
    FROM unnest(@concept_terms::text[]) AS t
    WHERE btrim(t) <> ''
),
-- The head word of a multi-word request, but only when the shop names nothing
-- at all by it.
--
-- "мясо" is such a word: no product is called that, so a concept is the only
-- way the shop can express it, and without this fallback "куриное мясо" is
-- unanswerable. "масло" is not: seventy-six products carry it in their names,
-- so the shop says what it sells plainly, and a phrase that still finds
-- nothing means the shop does not stock that particular oil. Falling back
-- there answered a request for sesame oil with sunflower.
heads AS (
    SELECT (regexp_split_to_array(term, '\s+'))[
               array_length(regexp_split_to_array(term, '\s+'), 1)
           ] AS head
    FROM asked
    WHERE array_length(regexp_split_to_array(term, '\s+'), 1) > 1
),
unnamed_heads AS (
    SELECT h.head
    FROM heads h
    WHERE plainto_tsquery('russian', h.head)::text <> ''
      AND NOT EXISTS (
          SELECT 1
          FROM products p
          WHERE p.source = @source::smallint
            AND p.deleted_at IS NULL
            AND p.stock > 0
            AND (NOT @exclude_rx::bool OR NOT p.is_rx)
            AND to_tsvector('russian', p.search_text)
                @@ plainto_tsquery('russian', h.head)
      )
),
asked_keys AS (
    SELECT term AS key FROM asked
    UNION
    SELECT head FROM unnamed_heads
),
named AS (
    SELECT COALESCE(array_agg(DISTINCT a.concept), '{}') AS concepts
    FROM concept_aliases a
    WHERE a.alias = ANY (SELECT key FROM asked_keys)
),
q AS (
    SELECT
        strict.q AS strict_q,
        loose.q  AS loose_q,
        named.concepts,
        EXISTS (
            SELECT 1
            FROM products h
            WHERE h.source = @source::smallint
              AND h.deleted_at IS NULL
              AND h.stock > 0
              AND (NOT @exclude_rx::bool OR NOT h.is_rx)
              AND strict.q IS NOT NULL
              AND to_tsvector('russian', h.search_text) @@ strict.q
        ) AS strict_stocked
    FROM strict, loose, named
)
SELECT
    p.id, p.ext_id, p.name,
    -- The price a buyer would actually pay, expiry discount included.
    --
    -- `price` rather than a separate field, so that everything downstream —
    -- the pack arithmetic, the basket total, the receipt — is right without
    -- being told about markdowns. `list_price` beside it is what the label
    -- says, kept so the card can strike it through: a lower number with
    -- nothing to compare it to is not a discount, it is just a price.
    (p.price * (100 - COALESCE(md.discount_pct, 0)::numeric) / 100)::numeric(12,2) AS price,
    p.price AS list_price,
    COALESCE(md.discount_pct, 0)::smallint AS discount_pct,
    md.ends_on AS discount_until,
    p.stock, p.is_rx,
    p.image_url, p.image_alt, p.brand, p.volume_ml, p.actives, p.spf,
    -- What this bottle smells of, for the pick that happens after this query.
    --
    -- The ORDER BY below is not enough on its own, and believing it was is how
    -- the fix for «свежий» → восточные failed the first time. Rows come back in
    -- the right order and then pickForRequest re-chooses among them on pack fit
    -- and price, which throws that order away. It needs the column in its hand,
    -- exactly as it needs by_name.
    p.fragrance_family,
    (
        CASE
            WHEN q.strict_stocked
                THEN q.strict_q IS NOT NULL AND to_tsvector('russian', p.search_text) @@ q.strict_q
            ELSE q.loose_q IS NOT NULL AND to_tsvector('russian', p.search_text) @@ q.loose_q
        END
    )::boolean AS by_name
FROM products p
LEFT JOIN product_markdowns md ON md.product_id = p.id, q
WHERE p.source = @source::smallint
  AND p.deleted_at IS NULL
  AND p.stock > 0
  AND (NOT @exclude_rx::bool OR NOT p.is_rx)
  -- The domain boundary, invisible until the worker has read the product.
  AND (@domain::text = '' OR p.domain IS NULL OR p.domain = @domain::text)
  AND (
        (q.strict_q IS NOT NULL AND to_tsvector('russian', p.search_text) @@ q.strict_q)
        OR (
            p.tags && q.concepts
            AND (
                NOT q.strict_stocked
                OR to_tsvector('russian', p.search_text) @@ q.strict_q
            )
        )
      )
ORDER BY
    -- Products meant for this skin first. A preference, not a filter: the
    -- shelf is small, and emptying a list because nothing is tagged for a
    -- combination skin serves nobody.
    (@skin_type::text <> '' AND p.skin_types @> ARRAY[@skin_type::text]) DESC,
    -- The smell the buyer asked for, on the same terms and for the same
    -- reason. Three ranks rather than two, because a mismatch here is worse
    -- than an absence: a product with no family recorded might still be right,
    -- while an oriental offered to somebody who pressed «Свежий» is the exact
    -- turn this column was added for.
    --
    --   1  this is the family that was asked for
    --   0  nothing was asked, or this product's family is unknown
    --  -1  a family was asked for and this is a different one
    --
    -- Still a preference. A shop with no fresh perfume in stock should show
    -- the oriental it does have, under a note, rather than an empty shelf.
    (CASE
        WHEN @fragrance::text = ''              THEN 0
        WHEN p.fragrance_family IS NULL         THEN 0
        WHEN p.fragrance_family = @fragrance::text THEN 1
        ELSE -1
     END) DESC,
    by_name DESC,
    -- How many of the asked-for words the name carries. Inside a concept this
    -- is what separates the chicken from the lamb.
    (
        SELECT count(*)
        FROM words w
        WHERE to_tsvector('russian', p.search_text) @@ plainto_tsquery('russian', w.word)
    ) DESC,
    ts_rank(to_tsvector('russian', p.search_text), q.loose_q) DESC,
    -- Cheapest last, and cheapest means what is paid, not what is printed.
    (p.price * (100 - COALESCE(md.discount_pct, 0)::numeric) / 100)
LIMIT @row_limit;

-- name: PriceCandidatesByPrefix :many
-- A prefix hit on the name is always a name match, so the shape stays the same
-- as PriceCandidates and the two can be treated interchangeably. That includes
-- the discount columns: a struck-through price has to appear whichever branch
-- of candidatesFor found the product.
SELECT p.id, p.ext_id, p.name,
       (p.price * (100 - COALESCE(md.discount_pct, 0)::numeric) / 100)::numeric(12,2) AS price,
       p.price AS list_price,
       COALESCE(md.discount_pct, 0)::smallint AS discount_pct,
       md.ends_on AS discount_until,
       p.stock, p.is_rx,
       p.image_url, p.image_alt, p.brand, p.volume_ml, p.actives, p.spf,
       p.fragrance_family,
       true AS by_name
FROM products p
LEFT JOIN product_markdowns md ON md.product_id = p.id
WHERE p.source = @source::smallint
  AND p.deleted_at IS NULL
  AND p.stock > 0
  AND (NOT @exclude_rx::bool OR NOT p.is_rx)
  AND p.name ILIKE @prefix::text || '%'
ORDER BY
    (@skin_type::text <> '' AND p.skin_types @> ARRAY[@skin_type::text]) DESC,
    -- The same three ranks as PriceCandidates, so the two stay interchangeable
    -- in what they put first as well as in what they return. See the comment
    -- there for why a mismatch sorts below an unknown.
    (CASE
        WHEN @fragrance::text = ''              THEN 0
        WHEN p.fragrance_family IS NULL         THEN 0
        WHEN p.fragrance_family = @fragrance::text THEN 1
        ELSE -1
     END) DESC,
    (p.price * (100 - COALESCE(md.discount_pct, 0)::numeric) / 100)
LIMIT @row_limit;

-- name: CreateCartGoal :one
INSERT INTO cart_goals (cart_id, goal, position)
VALUES (@cart_id::bigint, @goal::text, @position::int)
RETURNING id, cart_id, goal, position, created_at;

-- name: FindCartGoal :one
SELECT id, cart_id, goal, position, created_at
FROM cart_goals
WHERE cart_id = @cart_id::bigint AND goal = @goal::text
ORDER BY id
LIMIT 1;

-- name: NextCartGoalPosition :one
SELECT COALESCE(max(position) + 1, 0)::int AS next
FROM cart_goals
WHERE cart_id = @cart_id::bigint;

-- name: ListCartGoals :many
SELECT id, cart_id, goal, position, created_at
FROM cart_goals
WHERE cart_id = @cart_id::bigint
ORDER BY position, id;

-- name: SetCartItemExcluded :one
UPDATE cart_items
SET excluded = @excluded::boolean
WHERE id = @id::bigint
RETURNING id, cart_id, excluded;

-- name: GetCartItemFull :one
SELECT
    i.id,
    i.cart_id,
    i.goal_id,
    i.source_id,
    i.query,
    i.requested_qty,
    i.requested_unit,
    i.role,
    i.excluded,
    i.skin_type,
    i.fragrance,
    c.status,
    c.user_id
FROM cart_items i
JOIN carts c ON c.id = i.cart_id
WHERE i.id = @id::bigint AND c.user_id = @user_id::bigint;

-- name: ConsultCartProducts :many
-- What is actually on screen, for a question about it.
--
-- "Сравни их" means the products the buyer is looking at, and the consultation
-- had no way to see them: it was answering from the words of the conversation
-- alone, so a list of hand creams was compared as lip balms because the phrase
-- said "бальзам". This is the shelf the pronoun refers to.
--
-- Only chosen rows, and only from a draft cart: once a list is confirmed the
-- chat is closed, and an abandoned older cart is not what "их" means.
SELECT
    p.name,
    COALESCE(p.brand, '')        AS brand,
    COALESCE(p.product_type, '') AS product_type,
    -- What this line is actually costing the buyer, from the basket itself
    -- rather than from the catalogue. If a batch was marked down after the
    -- list was built, the price on screen is the one that was frozen then, and
    -- the answer to "сколько выйдет" has to match the screen.
    sel.price,
    COALESCE(md.discount_pct, 0)::smallint AS discount_pct,
    md.ends_on AS discount_until,
    p.volume_ml,
    p.actives,
    p.spf,
    p.skin_types,
    p.concerns,
    i.query
FROM cart_item_products sel
JOIN cart_items i ON i.id = sel.item_id
JOIN carts     c ON c.id = i.cart_id
JOIN products  p ON p.id = sel.product_id
LEFT JOIN product_markdowns md ON md.product_id = p.id
WHERE c.session_id = @session_id::bigint
  AND c.status = 'draft'
  AND NOT i.excluded
  AND p.deleted_at IS NULL
ORDER BY i.position, i.id, sel.id
LIMIT 12;
