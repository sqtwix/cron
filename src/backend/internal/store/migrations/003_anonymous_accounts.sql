-- Accounts are created before the mobile app registers a push destination.
ALTER TABLE users DROP CONSTRAINT users_check;
