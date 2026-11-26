-- Passing someone who liked you clears their like. Undoing that pass must
-- bring the like back, so the pass keeps what it cleared.
ALTER TABLE swipes
    ADD COLUMN cleared_like_direction VARCHAR(20),
    ADD COLUMN cleared_like_at TIMESTAMPTZ;
