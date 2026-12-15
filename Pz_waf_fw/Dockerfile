# Nginx con ModSecurity v3 y OWASP CRS 4.31.0 (imagen oficial de CRS, amd64 y arm64).
# Versión fijada: para actualizar, cambia la etiqueta y revisa crs_setup_version en
# waf/modsecurity/crs-setup.conf.
FROM owasp/modsecurity-crs:4.31.0-nginx-alpine-202612140612

# El maestro corre como root (igual que la imagen nginx anterior) para leer la llave TLS
# montada y para que Kubernetes pueda ajustar nginx.conf al arrancar; los workers bajan
# a "nginx" con la directiva user de nginx.conf.
USER root

# No se usa la configuración de la imagen: ni su server por defecto ni sus plantillas.
RUN rm -rf /etc/nginx/conf.d/* /etc/nginx/templates
COPY nginx.conf /etc/nginx/nginx.conf
COPY waf/ /etc/nginx/waf/
# Copia por defecto; Compose monta ./listas encima para editarlas sin reconstruir.
COPY listas/ /etc/nginx/listas/

EXPOSE 8080 8081

# Sin el entrypoint de la imagen: sus scripts generan la configuración desde plantillas y
# pisarían la nuestra. Lo que generaban está escrito a mano en waf/modsecurity/.
ENTRYPOINT []
CMD ["nginx", "-g", "daemon off;"]
