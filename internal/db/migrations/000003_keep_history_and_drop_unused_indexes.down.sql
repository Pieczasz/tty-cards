CREATE INDEX idx_matches_game_id ON matches (game_id);
CREATE INDEX idx_rankings_game_id ON rankings (game_id);
CREATE INDEX idx_matches_deleted_at ON matches(deleted_at);
CREATE INDEX idx_rankings_deleted_at ON rankings(deleted_at);
CREATE INDEX idx_games_deleted_at ON games(deleted_at);
CREATE INDEX idx_public_keys_deleted_at ON public_keys(deleted_at);
CREATE INDEX idx_users_deleted_at ON users(deleted_at);

ALTER TABLE rankings
    DROP CONSTRAINT rankings_game_id_fkey,
    ADD CONSTRAINT rankings_game_id_fkey FOREIGN KEY (game_id) REFERENCES games(id) ON DELETE CASCADE;
ALTER TABLE matches
    DROP CONSTRAINT matches_game_id_fkey,
    ADD CONSTRAINT matches_game_id_fkey FOREIGN KEY (game_id) REFERENCES games(id) ON DELETE CASCADE;
ALTER TABLE match_participants
    DROP CONSTRAINT match_participants_user_id_fkey,
    ADD CONSTRAINT match_participants_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;
