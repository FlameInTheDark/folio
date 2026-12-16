CREATE USER kratos WITH PASSWORD 'kratos_secret';
CREATE DATABASE kratos OWNER kratos;

CREATE USER app WITH PASSWORD 'app_secret';
CREATE DATABASE app OWNER app;

\connect app
    GRANT ALL ON SCHEMA public TO app;

\connect kratos
    GRANT ALL ON SCHEMA public TO kratos;
