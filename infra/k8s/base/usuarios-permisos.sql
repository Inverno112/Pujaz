-- CloudNativePG corre el script inicial como superusuario: el servicio (pujaz_user) necesita
-- permiso sobre las tablas y secuencias que creó.
GRANT ALL ON ALL TABLES IN SCHEMA public TO pujaz_user;
GRANT ALL ON ALL SEQUENCES IN SCHEMA public TO pujaz_user;
