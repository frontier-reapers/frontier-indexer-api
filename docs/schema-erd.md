# Frontier Indexer Schema — Entity Relationship Diagrams

This document captures the complete `indexer` PostgreSQL 17 / TimescaleDB schema observed via an authorized read-only inspection on **2026-12-29** (schema metadata only; no live rows or credentials).

- **Total tables:** `99` (`35` standard current-state / metadata tables + `64` TimescaleDB hypertables: `killmails`, `eve_coin_flows`, and `62` append-only `events_*` tables).
- **Foreign keys:** PostgreSQL defines **zero enforced `FOREIGN KEY` constraints** in `indexer`. Every relationship shown below is **logical**, joined via Sui object IDs (`entity_id`, `grid_id`, `manifest_id`, `policy_id`, `table_id`, `variant_object_id`, `owner_address`) or tenant-scoped `item_id` values.
- **Mermaid type conventions:** `numeric_array`, `bigint_array`, and `text_array` denote PostgreSQL `numeric[]`, `bigint[]`, and `text[]`. Key annotations use `PK` (primary key), `UK` (unique constraint), and `FK` (logical foreign key).

---

## 1. Core Entities, Characters, Killmails & EVE Economy (12 tables)

`killmails` and `eve_coin_flows` are TimescaleDB hypertables partitioned by `occurred_at`.

```mermaid
erDiagram
    entities {
        varchar id PK
        int8 version
        varchar item_id
        text tenant
        varchar access_cap_id FK "nullable"
        numeric_array component_ids
        int8 checkpoint_updated
    }
    character_identities {
        varchar id PK
        varchar entity_id UK,FK
        numeric component_id
        int8 version
        text name "nullable"
        varchar tribe_id
        varchar owner_address FK
        int8 checkpoint_updated
    }
    entity_metadata {
        varchar id PK
        varchar entity_id UK,FK
        numeric component_id
        int8 version
        text name
        text description
        text url
        int8 checkpoint_updated
    }
    entity_dockings {
        varchar entity_id PK,FK
        varchar docked_entity_id PK,FK
        varchar df_object_id
        int8 checkpoint_updated
    }
    entity_actions {
        varchar entity_id PK,FK
        text scope PK
        text name PK
        int8 version
        varchar df_object_id
        int8 checkpoint_updated
    }
    entity_action_requirements {
        varchar entity_id PK,FK
        text scope PK
        text action_name PK
        int4 requirement_index PK
        text type_name
        varchar package_id
        text module_name
        text struct_name
        numeric component_id "nullable"
        text data
        int8 checkpoint_updated
    }
    killmails {
        varchar id PK
        int8 version
        varchar kill_id
        text tenant
        timestamptz occurred_at PK
        varchar solar_system_id
        text loss_type
        varchar killer_id FK
        varchar victim_id FK
        varchar reporter_id FK
    }
    address_aliases {
        varchar address PK
        varchar alias PK
        int8 checkpoint_updated
    }
    eve_currency {
        varchar id PK
        int2 decimals
        text name
        text symbol
        text description
        text icon_url
        numeric total_supply "nullable"
        int8 checkpoint_updated
    }
    eve_coins {
        varchar id PK
        numeric balance
        varchar owner_address FK
        text owner_kind
        int8 checkpoint_updated
    }
    eve_coin_flows {
        varchar flow_id PK
        timestamptz occurred_at PK
        varchar tx_digest
        varchar sender FK
        varchar owner_address FK
        text owner_kind
        numeric amount_in
        numeric amount_out
        numeric net_delta
        int8 checkpoint
    }
    eve_treasury {
        varchar id PK
        numeric balance
        varchar owner_address FK
        int8 checkpoint_updated
    }
    entities ||--o| character_identities : "entity_id"
    entities ||--o| entity_metadata : "entity_id"
    entities ||--o{ entity_dockings : "entity_id / docked_entity_id"
    entities ||--o{ entity_actions : "entity_id"
    entity_actions ||--o{ entity_action_requirements : "entity_id, scope, action_name"
    entities ||--o{ killmails : "tenant + item_id = killer_id / victim_id / reporter_id"
    character_identities ||--o{ address_aliases : "owner_address = address"
    character_identities ||--o{ eve_coins : "owner_address"
    character_identities ||--o{ eve_coin_flows : "owner_address / sender"
    eve_currency ||--o{ eve_coins : "currency metadata"
    eve_currency ||--o{ eve_treasury : "treasury"
```

---

## 2. Access Control, Policies, Manifests & ACLs (7 tables)

Assemblies (non-character rows in `entities`) link to their owning character through `entities.access_cap_id -> access_caps.id`, where `access_caps.owner_address` matches the owning character's `entities.id`. `admin_acl_entries` is backed by a Sui table object registered in `system_table_registry.table_id`.

```mermaid
erDiagram
    entities {
        varchar id PK
        varchar item_id
        text tenant
        varchar access_cap_id FK "nullable"
    }
    character_identities {
        varchar id PK
        varchar entity_id UK,FK
        varchar tribe_id
        varchar owner_address FK
    }
    system_table_registry {
        varchar table_id PK
        varchar parent_id
    }
    access_caps {
        varchar id PK
        int8 version
        varchar entity_id FK
        bool transferable
        varchar owner_address FK
        text owner_kind
        int8 checkpoint_updated
    }
    entity_policies {
        varchar id PK
        varchar entity_id UK,FK
        int8 version
        bool open
        text status
        varchar manifest_id FK "nullable"
        int8 checkpoint_updated
    }
    entity_policy_rules {
        varchar policy_id PK,FK
        varchar entity_id FK
        text permission PK
        text action PK
        int4 requirement_index PK
        text type_name
        varchar package_id
        text module_name
        text struct_name
        numeric component_id "nullable"
        text data
        int8 checkpoint_updated
    }
    manifests {
        varchar id PK
        int8 version
        varchar cap_id FK
        text name
        varchar characters_table_id FK
        int8 roster_version
        int8 checkpoint_updated
    }
    manifest_caps {
        varchar id PK
        varchar manifest_id FK
        varchar owner_address FK
        text owner_kind
        int8 checkpoint_updated
    }
    manifest_characters {
        varchar table_id PK,FK
        varchar manifest_id FK
        varchar character_id PK,FK
        varchar entry_object_id
        int8 checkpoint_updated
    }
    admin_acl_entries {
        varchar table_id PK,FK
        varchar acl_id
        text role
        varchar address PK,FK
        varchar entry_object_id
        int8 checkpoint_updated
    }
    entities ||--o| access_caps : "access_cap_id = id / entity_id"
    character_identities ||--o{ access_caps : "entity_id = owner_address (assemblies)"
    entities ||--o| entity_policies : "entity_id"
    entity_policies ||--o{ entity_policy_rules : "policy_id"
    manifests ||--o{ entity_policies : "manifest_id"
    manifests ||--|| manifest_caps : "cap_id = id / manifest_id"
    manifests ||--o{ manifest_characters : "manifest_id / characters_table_id = table_id"
    character_identities ||--o{ manifest_characters : "character_id"
    system_table_registry ||--o{ admin_acl_entries : "table_id"
```

---

## 3. Creation Layouts, Modules, Inventories & Variants (10 tables)

`creation_layout_sections`, `creation_layout_modules`, and `inventory_balances` are Sui dynamic-table projections whose `table_id` objects are registered in `system_table_registry`.

```mermaid
erDiagram
    entities {
        varchar id PK
        varchar item_id
        text tenant
    }
    creation_layouts {
        varchar id PK
        varchar entity_id UK,FK
        numeric component_id
        int8 version
        numeric_array section_ids
        varchar sections_table_id FK
        varchar module_to_section_table_id FK
        int8 checkpoint_updated
    }
    creation_layout_sections {
        varchar table_id PK,FK
        varchar entity_id FK
        numeric section_id PK
        numeric_array module_ids
        varchar entry_object_id
        int8 checkpoint_updated
    }
    creation_layout_modules {
        varchar table_id PK,FK
        varchar entity_id FK
        numeric module_id PK
        numeric section_id
        varchar entry_object_id
        int8 checkpoint_updated
    }
    generic_modules {
        varchar id PK
        varchar entity_id FK
        numeric component_id
        int8 version
        text name "nullable"
        int8 type_id
        text data
        int8 checkpoint_updated
    }
    inventories {
        varchar id PK
        varchar entity_id FK
        numeric component_id
        int8 version
        text name "nullable"
        int8 type_id
        int8 capacity
        int8 used
        varchar balances_table_id FK
        int8 checkpoint_updated
    }
    inventory_balances {
        varchar table_id PK,FK
        text tenant PK,FK
        int8 type_id PK,FK
        numeric variant_id PK,FK
        int8 quantity
        int8 unit_volume
        int2 decimals
        varchar entry_object_id
        int8 checkpoint_updated
    }
    variants {
        varchar id PK
        text tenant UK
        int8 type_id UK
        numeric variant_id UK
        int2 decimals
        text quantity_kind
        int8 unit_volume
    }
    variant_properties {
        varchar variant_object_id PK,FK
        int4 property_id PK
        numeric magnitude
        bool negative
    }
    fuel_bays {
        varchar id PK
        varchar entity_id FK
        numeric component_id
        int8 version
        text name "nullable"
        int8 checkpoint_updated
    }
    generators {
        varchar id PK
        varchar entity_id FK
        numeric component_id
        int8 version
        text name "nullable"
        int8 checkpoint_updated
    }
    entities ||--o| creation_layouts : "entity_id"
    creation_layouts ||--o{ creation_layout_sections : "sections_table_id = table_id"
    creation_layouts ||--o{ creation_layout_modules : "module_to_section_table_id = table_id"
    creation_layout_sections ||--o{ creation_layout_modules : "entity_id, section_id"
    entities ||--o{ generic_modules : "entity_id"
    entities ||--o{ fuel_bays : "entity_id"
    entities ||--o{ generators : "entity_id"
    entities ||--o{ inventories : "entity_id"
    inventories ||--o{ inventory_balances : "balances_table_id = table_id"
    variants ||--o{ variant_properties : "variant_object_id"
    variants ||--o{ inventory_balances : "tenant, type_id, variant_id"
```

---

## 4. Power Grids (5 tables)

Every assembly in the observed sample has a `power_grids` row; `power_grid_modules`, `power_grid_generators`, `power_grid_fuel_bays`, and `power_grid_stashed_fuels` attach to the grid by `grid_id`.

```mermaid
erDiagram
    entities {
        varchar id PK
        varchar item_id
        text tenant
    }
    generic_modules {
        varchar id PK
        varchar entity_id FK
        numeric component_id
    }
    generators {
        varchar id PK
        varchar entity_id FK
        numeric component_id
    }
    fuel_bays {
        varchar id PK
        varchar entity_id FK
        numeric component_id
    }
    power_grids {
        varchar id PK
        varchar entity_id UK,FK
        numeric component_id
        int8 version
        bool on_at_last_settled
        int8 last_settled_ms
        int8 checkpoint_updated
    }
    power_grid_modules {
        varchar grid_id PK,FK
        varchar entity_id FK
        numeric module_id PK
        int8 power_req
        text draw_kind
        int8 priority
        int8 line_loss
        bool desired_online
        int8 active_draw_at_last_settled
        int8 checkpoint_updated
    }
    power_grid_generators {
        varchar grid_id PK,FK
        varchar entity_id FK
        numeric generator_id PK
        int8 fuel_type
        bigint_array selectable_fuel_types
        int8 max_output_mw
        int8 impulse_limit
        int8 volatility_limit
        bool online
        int8 checkpoint_updated
    }
    power_grid_fuel_bays {
        varchar grid_id PK,FK
        varchar entity_id FK
        numeric fuel_bay_id PK
        int8 capacity
        int8 containment_rating
        bool online
        int8 fuel_type "nullable"
        int8 fuel_quantity
        int8 fuel_impulse
        int8 fuel_containment_burden
        int8 fuel_volatility
        int8 fuel_thermal_inefficiency
        int8 fuel_unit_volume
        int8 checkpoint_updated
    }
    power_grid_stashed_fuels {
        varchar grid_id PK,FK
        varchar entity_id FK
        numeric fuel_bay_id PK,FK
        int8 fuel_type "nullable"
        int8 quantity
        int8 impulse
        int8 containment_burden
        int8 volatility
        int8 thermal_inefficiency
        int8 unit_volume
        int8 checkpoint_updated
    }
    entities ||--o| power_grids : "entity_id"
    power_grids ||--o{ power_grid_modules : "grid_id"
    power_grids ||--o{ power_grid_generators : "grid_id"
    power_grids ||--o{ power_grid_fuel_bays : "grid_id"
    power_grids ||--o{ power_grid_stashed_fuels : "grid_id"
    power_grid_fuel_bays ||--o{ power_grid_stashed_fuels : "grid_id, fuel_bay_id"
    generic_modules ||--o| power_grid_modules : "entity_id + component_id = module_id"
    generators ||--o| power_grid_generators : "entity_id + component_id = generator_id"
    fuel_bays ||--o| power_grid_fuel_bays : "entity_id + component_id = fuel_bay_id"
```

---

## 5. Indexer System & Pipeline Metadata (3 tables)

`system_table_registry.table_id` maps Sui backing table objects to `admin_acl_entries`, `creation_layout_sections`, `creation_layout_modules`, `inventory_balances`, and `manifest_characters`.

```mermaid
erDiagram
    admin_acl_entries {
        varchar table_id PK,FK
        varchar address PK,FK
    }
    creation_layout_sections {
        varchar table_id PK,FK
        numeric section_id PK
    }
    creation_layout_modules {
        varchar table_id PK,FK
        numeric module_id PK
    }
    inventory_balances {
        varchar table_id PK,FK
        text tenant PK,FK
        int8 type_id PK,FK
        numeric variant_id PK,FK
    }
    manifest_characters {
        varchar table_id PK,FK
        varchar character_id PK,FK
    }
    watermarks {
        text pipeline PK
        int8 epoch_hi_inclusive
        int8 checkpoint_hi_inclusive
        int8 tx_hi
        int8 timestamp_ms_hi_inclusive
        int8 reader_lo
        timestamp pruner_timestamp
        int8 pruner_hi
        bytea chain_id "nullable"
    }
    system_table_registry {
        varchar table_id PK
        varchar parent_id
        varchar package_id
        text module_name
        text struct_name
        text field_name
        text key_type
        text value_type
        int8 checkpoint_updated
    }
    __diesel_schema_migrations {
        varchar version PK
        timestamp run_on
    }
    system_table_registry ||--o{ admin_acl_entries : "table_id"
    system_table_registry ||--o{ creation_layout_sections : "table_id"
    system_table_registry ||--o{ creation_layout_modules : "table_id"
    system_table_registry ||--o{ inventory_balances : "table_id"
    system_table_registry ||--o{ manifest_characters : "table_id"
```

---

## 6. Append-Only Event Hypertables (`events_*`, 62 tables)

All 62 `events_*` tables are TimescaleDB hypertables keyed by `(event_id, occurred_at)`. They record immutable state-transition history corresponding to the current-state tables in Sections 1–4.

### 6a. Entity, Character, Access & Manifest Events (19 tables)

```mermaid
erDiagram
    entities {
        varchar id PK
    }
    character_identities {
        varchar id PK
    }
    access_caps {
        varchar id PK
    }
    manifests {
        varchar id PK
    }
    events_entity_created {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        varchar item_id
        text tenant
    }
    events_entity_deleted {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        varchar item_id
        text tenant
    }
    events_entity_docked {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar target_id FK
        varchar chaser_id FK
    }
    events_entity_undocked {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar target_id FK
        varchar chaser_id FK
    }
    events_metadata_changed {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        varchar item_id
        text tenant
        text name
        text description
        text url
    }
    events_character_created {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar character_id FK
        varchar item_id
        text tenant
        varchar tribe_id
        varchar owner_address
    }
    events_character_updated {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar character_id FK
        varchar item_id
        text tenant
        varchar tribe_id
    }
    events_access_cap_created {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar cap_id FK
        varchar entity_id FK
    }
    events_access_cap_destroyed {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar cap_id FK
        varchar entity_id FK
    }
    events_access_manifest_attached {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        varchar manifest_id FK
    }
    events_access_manifest_detached {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
    }
    events_access_open_changed {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        bool open
    }
    events_access_rule_changed {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        text permission
        text action "nullable"
        bool is_set
    }
    events_access_status_changed {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        text status
    }
    events_manifest_created {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar manifest_id FK
        varchar cap_id FK
        text name
    }
    events_manifest_deleted {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar manifest_id FK
    }
    events_manifest_renamed {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar manifest_id FK
        text name
    }
    events_manifest_characters_added {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar manifest_id FK
        text_array characters
    }
    events_manifest_characters_removed {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar manifest_id FK
        text_array characters
        int8 roster_version
    }
    entities ||--o{ events_entity_created : "entity_id"
    entities ||--o{ events_entity_deleted : "entity_id"
    entities ||--o{ events_entity_docked : "target_id / chaser_id"
    entities ||--o{ events_entity_undocked : "target_id / chaser_id"
    entities ||--o{ events_metadata_changed : "entity_id"
    character_identities ||--o{ events_character_created : "character_id"
    character_identities ||--o{ events_character_updated : "character_id"
    access_caps ||--o{ events_access_cap_created : "cap_id"
    access_caps ||--o{ events_access_cap_destroyed : "cap_id"
    entities ||--o{ events_access_manifest_attached : "entity_id"
    entities ||--o{ events_access_manifest_detached : "entity_id"
    entities ||--o{ events_access_open_changed : "entity_id"
    entities ||--o{ events_access_rule_changed : "entity_id"
    entities ||--o{ events_access_status_changed : "entity_id"
    manifests ||--o{ events_manifest_created : "manifest_id"
    manifests ||--o{ events_manifest_deleted : "manifest_id"
    manifests ||--o{ events_manifest_renamed : "manifest_id"
    manifests ||--o{ events_manifest_characters_added : "manifest_id"
    manifests ||--o{ events_manifest_characters_removed : "manifest_id"
```

### 6b. Layout, Inventory, Item & Variant Events (17 tables)

```mermaid
erDiagram
    entities {
        varchar id PK
    }
    variants {
        varchar id PK
    }
    events_layout_section_added {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric section_id
        numeric_array module_ids
    }
    events_layout_section_removed {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric section_id
    }
    events_layout_module_added {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric section_id
        numeric module_id
    }
    events_layout_module_removed {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric section_id
        numeric module_id
    }
    events_layout_module_section_migrated {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric from_section_id
        numeric to_section_id
        numeric module_id
    }
    events_layout_uninstalled {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
    }
    events_inventory_installed {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric component_id
        int8 inventory_type_id
        text name "nullable"
        int8 capacity
    }
    events_inventory_migrated {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar from_entity_id FK
        varchar to_entity_id FK
        numeric component_id
        int8 inventory_type_id
        int8 capacity
        int8 used
    }
    events_inventory_uninstalled {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric component_id
        int8 used_before
        int8 balance_count
        int8 batch_count
    }
    events_item_minted {
        varchar event_id PK
        timestamptz occurred_at PK
        text tenant
        int8 type_id
        numeric variant_id
        int8 quantity
        varchar entity_id FK
        numeric component_id
        int8 balance_after
        int8 used_after
    }
    events_item_burned {
        varchar event_id PK
        timestamptz occurred_at PK
        text tenant
        int8 type_id
        numeric variant_id
        int8 quantity
        varchar entity_id FK
        numeric component_id
        int8 balance_after
        int8 used_after
    }
    events_item_deposited {
        varchar event_id PK
        timestamptz occurred_at PK
        text tenant
        int8 type_id
        numeric variant_id
        int8 quantity
        varchar entity_id FK
        numeric component_id
        varchar transit_id
        int8 balance_after
        int8 used_after
    }
    events_item_withdrawn {
        varchar event_id PK
        timestamptz occurred_at PK
        text tenant
        int8 type_id
        numeric variant_id
        int8 quantity
        varchar entity_id FK
        numeric component_id
        varchar transit_id
        int8 balance_after
        int8 used_after
    }
    events_items_deposited {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric component_id
        int8 batch_index
        int8 batch_count
        int4 item_index
        text tenant
        int8 type_id
        numeric variant_id
        int8 quantity
        varchar transit_id
        int8 balance_after
        int8 used_after
    }
    events_items_withdrawn {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric component_id
        int8 batch_index
        int8 batch_count
        int4 item_index
        text tenant
        int8 type_id
        numeric variant_id
        int8 quantity
        varchar transit_id
        int8 balance_after
        int8 used_after
    }
    events_items_destroyed {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric component_id
        int8 batch_index
        int4 item_index
        text tenant
        int8 type_id
        numeric variant_id
        int8 quantity
        int8 volume
    }
    events_variant_registered {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar variant_object_id FK
        text tenant
        int8 type_id
        numeric variant_id
        text quantity_kind
    }
    entities ||--o{ events_layout_section_added : "entity_id"
    entities ||--o{ events_layout_section_removed : "entity_id"
    entities ||--o{ events_layout_module_added : "entity_id"
    entities ||--o{ events_layout_module_removed : "entity_id"
    entities ||--o{ events_layout_module_section_migrated : "entity_id"
    entities ||--o{ events_layout_uninstalled : "entity_id"
    entities ||--o{ events_inventory_installed : "entity_id"
    entities ||--o{ events_inventory_migrated : "from_entity_id / to_entity_id"
    entities ||--o{ events_inventory_uninstalled : "entity_id"
    entities ||--o{ events_item_minted : "entity_id"
    entities ||--o{ events_item_burned : "entity_id"
    entities ||--o{ events_item_deposited : "entity_id"
    entities ||--o{ events_item_withdrawn : "entity_id"
    entities ||--o{ events_items_deposited : "entity_id"
    entities ||--o{ events_items_withdrawn : "entity_id"
    entities ||--o{ events_items_destroyed : "entity_id"
    variants ||--o{ events_variant_registered : "variant_object_id"
```

### 6c. Power Grid, Module, Generator & Fuel Events (26 tables)

```mermaid
erDiagram
    entities {
        varchar id PK
    }
    events_power_grid_installed {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric component_id
    }
    events_power_grid_uninstalled {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric component_id
    }
    events_power_toggled {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        bool is_on
    }
    events_power_draw_changed {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric module_id
        int8 active_draw
    }
    events_module_connected {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric module_id
        int8 line_loss
        int8 priority
    }
    events_module_disconnected {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric module_id
    }
    events_module_desired_state_changed {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric module_id
        bool online
    }
    events_module_power_spec_changed {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        varchar item_id
        text tenant
        numeric module_id
        int8 power_req
        text draw_kind
    }
    events_module_priority_changed {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric module_id
        int8 priority
    }
    events_generator_installed {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric component_id
    }
    events_generator_uninstalled {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric component_id
    }
    events_generator_connected {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric generator_id
        int8 fuel_type
        bigint_array selectable_fuel_types
        int8 max_output_mw
        int8 impulse_limit
        int8 volatility_limit
    }
    events_generator_disconnected {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric generator_id
    }
    events_generator_fuel_type_changed {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric generator_id
        int8 fuel_type
    }
    events_generator_output_changed {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        varchar item_id
        text tenant
        numeric generator_id
        int8 max_output_mw
    }
    events_generator_toggled {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric generator_id
        bool online
    }
    events_fuel_bay_installed {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric component_id
    }
    events_fuel_bay_uninstalled {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric component_id
    }
    events_fuel_bay_attached {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric fuel_bay_id
        int8 capacity
        int8 containment_rating
    }
    events_fuel_bay_detached {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric fuel_bay_id
    }
    events_fuel_bay_toggled {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric fuel_bay_id
        bool online
    }
    events_fuel_added {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric fuel_bay_id
        int8 fuel_type
        int8 amount
        int8 resulting_amount
        int8 resulting_impulse
        int8 resulting_containment_burden
        int8 resulting_volatility
        int8 resulting_thermal_inefficiency
        int8 resulting_unit_volume
    }
    events_fuel_withdrawn {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        int8 fuel_type
        numeric fuel_bay_id "nullable"
        int8 quantity
        int8 remaining
    }
    events_fuel_item_deposited {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar item_id
        text tenant
        int8 type_id
        numeric variant_id
        int8 quantity
        varchar entity_id FK
        numeric fuel_bay_id
    }
    events_fuel_load_destroyed {
        varchar event_id PK
        timestamptz occurred_at PK
        varchar entity_id FK
        numeric fuel_bay_id
        int8 fuel_type "nullable"
        int8 quantity
        int8 impulse
        int8 containment_burden
        int8 volatility
        int8 thermal_inefficiency
        int8 unit_volume
    }
    events_fuel_siphoned {
        varchar event_id PK
        timestamptz occurred_at PK
        text tenant
        varchar entity_id FK
        numeric fuel_bay_id
        int8 fuel_type
        int8 quantity
        int8 impulse
        int8 volatility
        int8 containment_burden
        int8 thermal_inefficiency
        int8 unit_volume
    }
    entities ||--o{ events_power_grid_installed : "entity_id"
    entities ||--o{ events_power_grid_uninstalled : "entity_id"
    entities ||--o{ events_power_toggled : "entity_id"
    entities ||--o{ events_power_draw_changed : "entity_id"
    entities ||--o{ events_module_connected : "entity_id"
    entities ||--o{ events_module_disconnected : "entity_id"
    entities ||--o{ events_module_desired_state_changed : "entity_id"
    entities ||--o{ events_module_power_spec_changed : "entity_id"
    entities ||--o{ events_module_priority_changed : "entity_id"
    entities ||--o{ events_generator_installed : "entity_id"
    entities ||--o{ events_generator_uninstalled : "entity_id"
    entities ||--o{ events_generator_connected : "entity_id"
    entities ||--o{ events_generator_disconnected : "entity_id"
    entities ||--o{ events_generator_fuel_type_changed : "entity_id"
    entities ||--o{ events_generator_output_changed : "entity_id"
    entities ||--o{ events_generator_toggled : "entity_id"
    entities ||--o{ events_fuel_bay_installed : "entity_id"
    entities ||--o{ events_fuel_bay_uninstalled : "entity_id"
    entities ||--o{ events_fuel_bay_attached : "entity_id"
    entities ||--o{ events_fuel_bay_detached : "entity_id"
    entities ||--o{ events_fuel_bay_toggled : "entity_id"
    entities ||--o{ events_fuel_added : "entity_id"
    entities ||--o{ events_fuel_withdrawn : "entity_id"
    entities ||--o{ events_fuel_item_deposited : "entity_id"
    entities ||--o{ events_fuel_load_destroyed : "entity_id"
    entities ||--o{ events_fuel_siphoned : "entity_id"
```
