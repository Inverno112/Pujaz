"""Pruebas de ModSecurity + OWASP CRS contra compose.tls.yml; sin dependencias Python externas.

Las peticiones legítimas de Pujaz deben llegar al upstream (200) y los ataques dentro del
cuerpo GraphQL deben quedarse en el firewall (403).
"""
import http.client
import json
import os
from pathlib import Path
import ssl
import unittest

CA = Path(__file__).resolve().parents[1] / 'certs/ca.crt'
PORTS = tuple(int(port) for port in os.getenv('TLS_TEST_PORTS', '18080,18081').split(','))

# JWT con la forma real (cabecera.carga.firma); el upstream de prueba no lo valida.
JWT = ('eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.'
       'eyJzdWIiOiI2NjFmMWM1ZTlhMmIzYzRkNWU2ZjcwODEiLCJlbWFpbCI6ImFuYUBjb3JyZW8uY29tIiwicm9sZSI6ImJ1eWVyIiwiaWF0IjoxNzY1NzQ0MDAwLCJleHAiOjE3NjU4MzA0MDB9.'
       'kq2u9Zq3Xh8bWm4t1Yc0pR7sVdLfNaEoGjHiUyTwQxM')

# Operaciones como las mandan los clientes (docs/contrato/schema.graphql, Pz_web_fe/src/api).
LEGITIMAS = {
    'login en línea': {
        'query': 'mutation { login(email: "ana@correo.com", password: "12345678") { token } }'},
    'login con variables': {
        'operationName': 'Login',
        'variables': {'email': 'ana@correo.com', 'password': 'Clave-Segura#2026'},
        'query': 'mutation Login($email: String!, $password: String!) {\n'
                 '  login(email: $email, password: $password) {\n    token\n    __typename\n  }\n}'},
    'registro': {
        'operationName': 'Register',
        'variables': {'input': {'name': 'José Pérez', 'email': 'jose.perez@correo.com',
                                'role': 'buyer', 'password': 'MiClave2026!'}},
        'query': 'mutation Register($input: RegisterInput!) {\n  register(input: $input) {\n'
                 '    token\n    user {\n      id\n      name\n      email\n    }\n  }\n}'},
    'listado': {'query': '{ items { id name } }'},
    'búsqueda': {
        'operationName': 'GetItems',
        'variables': {'search': 'reloj antiguo'},
        'query': 'query GetItems($search: String) {\n  items(search: $search) {\n    id\n    name\n'
                 '    description\n    category\n    images\n    basePrice\n    auction {\n      id\n'
                 '      currentPrice\n      status\n      endsAt\n    }\n  }\n}'},
    'detalle y subasta': {
        'operationName': 'GetItem',
        'variables': {'id': '42'},
        'query': 'query GetItem($id: ID!) {\n  item(id: $id) {\n    id\n    name\n    documents\n'
                 '    auction {\n      id\n      currentPrice\n      status\n    }\n  }\n'
                 '  auction(itemId: $id) {\n    id\n    currentPrice\n  }\n}'},
    'puja': {
        'operationName': 'PlaceBid',
        'variables': {'auctionId': '17', 'amount': 150000.5},
        'query': 'mutation PlaceBid($auctionId: ID!, $amount: Float!) {\n'
                 '  placeBid(auctionId: $auctionId, amount: $amount) {\n    id\n    amount\n'
                 '    createdAt\n    bidder {\n      id\n      name\n    }\n  }\n}'},
    'puja en línea': {'query': 'mutation { placeBid(auctionId: "17", amount: 2000) { id amount } }'},
    'recarga con código': {
        'operationName': 'Deposit',
        'variables': {'amount': 50000, 'promoCode': 'PUJAZ2026'},
        'query': 'mutation Deposit($amount: Float!, $promoCode: String!) {\n'
                 '  deposit(amount: $amount, promoCode: $promoCode) {\n    userId\n    available\n'
                 '    reserved\n    movements {\n      id\n      type\n      amount\n      createdAt\n'
                 '    }\n  }\n}'},
    'recarga con pasarela': {
        'operationName': 'StartTopup',
        'variables': {'amount': 20000},
        'query': 'mutation StartTopup($amount: Float!) {\n  startTopup(amount: $amount) {\n'
                 '    reference\n    checkoutUrl\n  }\n}'},
    'confirmar recarga': {
        'operationName': 'ConfirmTopup',
        'variables': {'reference': 'pz-topup-7f3c2a9e', 'transactionId': 'payment_4f1b2c3d4e5f'},
        'query': 'mutation ConfirmTopup($reference: String!, $transactionId: String) {\n'
                 '  confirmTopup(reference: $reference, transactionId: $transactionId) {\n'
                 '    topup {\n      reference\n      amount\n      status\n      reason\n    }\n'
                 '    wallet {\n      available\n    }\n  }\n}'},
    'publicar artículo': {
        'operationName': 'CreateItem',
        'variables': {'input': {
            'name': 'Silla de madera tallada',
            'description': 'Silla antigua en buen estado, con cojín nuevo. Medidas: 45 x 50 x 90 cm; '
                           'se entrega en Bogotá (incluye envío).',
            'category': 'Muebles',
            'images': ['https://images.unsplash.com/photo-1503602642458-232111445657?w=800'],
            'basePrice': 120000, 'endsAt': '2026-12-31T23:59:00.000Z'}},
        'query': 'mutation CreateItem($input: CreateItemInput!) {\n  createItem(input: $input) {\n'
                 '    id\n    name\n    auction {\n      id\n      endsAt\n    }\n  }\n}'},
    'perfil y notificaciones': {
        'query': 'query { me { id name email role } wallet { available reserved } '
                 'myNotifications { id type message createdAt } myDeliveries { id status } }'},
}

ATAQUES = {
    'inyección SQL en el login': {
        'query': 'mutation { login(email: "\' OR 1=1 --", password: "x") { token } }'},
    'inyección SQL en una variable': {
        'query': 'mutation Login($email: String!, $password: String!) '
                 '{ login(email: $email, password: $password) { token } }',
        'variables': {'email': "admin@correo.com' OR '1'='1' --", 'password': 'x'}},
    'XSS en una variable': {
        'query': 'mutation CreateItem($input: CreateItemInput!) { createItem(input: $input) { id } }',
        'variables': {'input': {'name': '<script>alert(1)</script>', 'basePrice': 1}}},
    'recorrido de directorios en una variable': {
        'query': 'query GetItem($id: ID!) { item(id: $id) { id } }',
        'variables': {'id': '../../../../etc/passwd'}},
}


class ModSecurityCRS(unittest.TestCase):
    def post(self, port, payload, headers=None):
        ctx = ssl.create_default_context(cafile=str(CA))
        conn = http.client.HTTPSConnection('localhost', port, context=ctx, timeout=5)
        conn.request('POST', '/graphql', body=json.dumps(payload), headers={
            'Content-Type': 'application/json', 'Accept': 'application/json', **(headers or {})})
        response = conn.getresponse()
        response.read()
        conn.close()
        return response.status

    def test_operaciones_legitimas_llegan_al_upstream(self):
        for port in PORTS:
            for nombre, payload in LEGITIMAS.items():
                with self.subTest(port=port, operacion=nombre):
                    self.assertEqual(self.post(port, payload, {'Authorization': f'Bearer {JWT}'}), 200)

    def test_post_con_expect_100_continue_pasa(self):
        # Dart (app móvil) y PowerShell mandan este encabezado en los POST.
        payload = LEGITIMAS[next(iter(LEGITIMAS))]
        for port in PORTS:
            with self.subTest(port=port):
                self.assertEqual(self.post(port, payload, {'Expect': '100-continue'}), 200)

    def test_cabecera_prohibida_sigue_bloqueada(self):
        for port in PORTS:
            with self.subTest(port=port):
                self.assertEqual(self.post(port, LEGITIMAS[next(iter(LEGITIMAS))],
                                           {'X-HTTP-Method-Override': 'DELETE'}), 403)

    def post_texto(self, headers, ruta='/'):
        ctx = ssl.create_default_context(cafile=str(CA))
        conn = http.client.HTTPSConnection('localhost', PORTS[0], context=ctx, timeout=5)
        conn.request('POST', ruta, body='["eyJhbGciOiJIUzI1NiJ9.e30.firma"]',
                     headers={'Content-Type': 'text/plain;charset=UTF-8', **headers})
        response = conn.getresponse()
        response.read()
        conn.close()
        return response.status

    def test_server_action_de_next_pasa(self):
        # La web guarda la cookie de sesión con una Server Action: POST text/plain con Next-Action.
        self.assertEqual(self.post_texto({'Next-Action': '7f3a9c0b1d2e4f5a6b7c8d9e0f1a2b3c4d5e6f70'}), 200)

    def test_text_plain_sin_next_action_sigue_bloqueado(self):
        self.assertEqual(self.post_texto({}), 403)

    def test_next_action_no_abre_text_plain_en_graphql(self):
        accion = {'Next-Action': '7f3a9c0b1d2e4f5a6b7c8d9e0f1a2b3c4d5e6f70'}
        self.assertEqual(self.post_texto(accion, '/graphql'), 403)

    def test_ataques_en_el_cuerpo_se_bloquean(self):
        for port in PORTS:
            for nombre, payload in ATAQUES.items():
                with self.subTest(port=port, ataque=nombre):
                    self.assertEqual(self.post(port, payload), 403)

    def test_json_invalido_no_esquiva_las_reglas(self):
        # Si el cuerpo no se puede analizar, ModSecurity lo rechaza en vez de dejarlo pasar sin revisar.
        for port in PORTS:
            ctx = ssl.create_default_context(cafile=str(CA))
            conn = http.client.HTTPSConnection('localhost', port, context=ctx, timeout=5)
            conn.request('POST', '/graphql', body='{"query": "<script>alert(1)</script>"',
                         headers={'Content-Type': 'application/json'})
            response = conn.getresponse()
            response.read()
            conn.close()
            self.assertIn(response.status, (400, 403))


if __name__ == '__main__':
    unittest.main(verbosity=2)
