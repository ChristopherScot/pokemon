-- Match api.BattleStatus so a typo cannot hide a waiting battle from
-- the lobby or send it through the wrong expiry check.
--
-- NOT VALID defers the scan to VALIDATE. The runner executes both
-- statements in one transaction, so the lock from ADD CONSTRAINT
-- still lasts through validation.
ALTER TABLE battles
    ADD CONSTRAINT battles_status_check
    CHECK (status IN ('waiting', 'active', 'finished')) NOT VALID;

ALTER TABLE battles VALIDATE CONSTRAINT battles_status_check;

-- Restrict seeded moves to the three damage classes in the catalogue.
ALTER TABLE moves
    ADD CONSTRAINT moves_damage_class_check
    CHECK (damage_class IN ('physical', 'special', 'status')) NOT VALID;

ALTER TABLE moves VALIDATE CONSTRAINT moves_damage_class_check;
