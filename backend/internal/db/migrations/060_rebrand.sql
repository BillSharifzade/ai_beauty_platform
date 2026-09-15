-- +goose Up
-- +goose StatementBegin

-- The product under its own name.
--
-- Until now the tenant, its shops and their codes carried the retailer's
-- brand: the tenant was «hayat», every shop code «hayat:hb-…», every shop
-- name «Hayat Beauty — …». The product is not the retailer, and a source
-- code is what an admin sees on the sources page and what the planner's
-- prompt lists, so the codes move to the product's own tenant — «lumi» —
-- and drop the chain's prefix: lumi:siema, lumi:sadbarg, lumi:vatan,
-- lumi:online. The shop names keep the place (the mall, the street) and
-- lose the chain. Everything keyed by id is untouched; the three tables
-- that store a code as text (the real online orders, the real SKU sales
-- and the plans saved with chat messages) are rewritten in step, so an old
-- session keeps routing to a shop that exists.

UPDATE tenants
   SET code = 'lumi', name = 'Lumi'
 WHERE code = 'hayat';

UPDATE sources
   SET code = 'lumi:' || regexp_replace(split_part(code, ':', 2), '^hb-', ''),
       name = regexp_replace(name, '^Hayat Beauty\s*[—–-]\s*', ''),
       description = regexp_replace(description, 'Hayat Beauty\s*[—–-]\s*', '')
 WHERE code LIKE 'hayat:%';

UPDATE online_orders
   SET tenant_code = 'lumi'
 WHERE tenant_code = 'hayat';

UPDATE online_orders
   SET source_code = 'lumi:' || regexp_replace(split_part(source_code, ':', 2), '^hb-', '')
 WHERE source_code LIKE 'hayat:%';

UPDATE real_sku_sales
   SET tenant_code = 'lumi'
 WHERE tenant_code = 'hayat';

UPDATE real_sku_sales
   SET source_code = 'lumi:' || regexp_replace(split_part(source_code, ':', 2), '^hb-', '')
 WHERE source_code LIKE 'hayat:%';

UPDATE chat_messages
   SET plan = regexp_replace(plan::text, '"hayat:hb-', '"lumi:', 'g')::jsonb
 WHERE plan::text LIKE '%"hayat:hb-%';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- Down restores the codes the previous code expects; the names stay.
UPDATE chat_messages
   SET plan = regexp_replace(plan::text, '"lumi:', '"hayat:hb-', 'g')::jsonb
 WHERE plan::text LIKE '%"lumi:%';
UPDATE real_sku_sales SET source_code = 'hayat:hb-' || split_part(source_code, ':', 2) WHERE source_code LIKE 'lumi:%';
UPDATE real_sku_sales SET tenant_code = 'hayat' WHERE tenant_code = 'lumi';
UPDATE online_orders SET source_code = 'hayat:hb-' || split_part(source_code, ':', 2) WHERE source_code LIKE 'lumi:%';
UPDATE online_orders SET tenant_code = 'hayat' WHERE tenant_code = 'lumi';
UPDATE sources SET code = 'hayat:hb-' || split_part(code, ':', 2) WHERE code LIKE 'lumi:%';
UPDATE tenants SET code = 'hayat' WHERE code = 'lumi';
-- +goose StatementEnd
