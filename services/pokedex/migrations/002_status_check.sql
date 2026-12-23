-- Keep status in sync with api.BattleStatus. NOT VALID defers the scan, but
-- both statements share one transaction, so ADD CONSTRAINT holds its lock
-- through validation.
ALTER TABLE battles
    ADD CONSTRAINT battles_status_check
    CHECK (status IN ('waiting', 'active', 'finished')) NOT VALID;

ALTER TABLE battles VALIDATE CONSTRAINT battles_status_check;

ALTER TABLE moves
    ADD CONSTRAINT moves_damage_class_check
    CHECK (damage_class IN ('physical', 'special', 'status')) NOT VALID;

ALTER TABLE moves VALIDATE CONSTRAINT moves_damage_class_check;
