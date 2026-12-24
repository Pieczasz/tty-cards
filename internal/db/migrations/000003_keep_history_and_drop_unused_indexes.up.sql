-- Locks every table while it runs: milliseconds on a small database, 0.6s at a million
-- matches, nearly all of it re-checking the foreign keys.

-- All of them first, in the order a match is saved: the old backend is still running, and
-- meeting its save halfway is a deadlock that leaves this migration marked dirty.
LOCK TABLE games, users, public_keys, rankings, matches, match_participants IN ACCESS EXCLUSIVE MODE;

-- Match history is kept (decision 11), so nothing may delete it by deleting something
-- else. Erasure anonymises the users row, and neither a user nor a game row is deleted
-- by the application; a stray DELETE by hand now fails instead of taking every match
-- with it. What still cascades has no meaning without its parent: a user's keys and
-- ratings, and the seats of a deleted match.
ALTER TABLE match_participants
    DROP CONSTRAINT match_participants_user_id_fkey,
    ADD CONSTRAINT match_participants_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE RESTRICT;
ALTER TABLE matches
    DROP CONSTRAINT matches_game_id_fkey,
    ADD CONSTRAINT matches_game_id_fkey FOREIGN KEY (game_id) REFERENCES games(id) ON DELETE RESTRICT;
ALTER TABLE rankings
    DROP CONSTRAINT rankings_game_id_fkey,
    ADD CONSTRAINT rankings_game_id_fkey FOREIGN KEY (game_id) REFERENCES games(id) ON DELETE RESTRICT;

-- Nearly every row has deleted_at NULL, which is what the queries ask for, so these
-- never narrow a read. The one query for the rest, the revival of a seat's soft-deleted
-- ranking, has the primary key.
DROP INDEX idx_users_deleted_at;
DROP INDEX idx_public_keys_deleted_at;
DROP INDEX idx_games_deleted_at;
DROP INDEX idx_rankings_deleted_at;
DROP INDEX idx_matches_deleted_at;

-- Only a DELETE on games used these, to find the rows that reference it. The
-- leaderboard has idx_rankings_game_elo, a seat's ranking has the primary key, and no
-- query reads matches by game.
DROP INDEX idx_rankings_game_id;
DROP INDEX idx_matches_game_id;
