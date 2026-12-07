# System Kontroli Dostępu QR — OSM Sosnowa

Kompletny system kontroli wejść i wyjść oparty na kodach QR dla **Ogólnokształcącej Szkoły Muzycznej I i II st. im. H. Wieniawskiego w Łodzi (OSM Sosnowa)**.

System składa się z dwóch komponentów napisanych w języku Go (1.23+):
1. **`wejscia-server`** (`https://wejscia.sosnowa.it`, domyślny port `8094`) — centralny panel zarządzania klasami, uczniami, rodzicami, regułami godzinowymi, generator PDF/QR/Wallet, wysyłka e-mail (SMTP) oraz dziennik obecności z graficznym **„Paseczkiem obecności”**.
2. **`wejscia-terminal`** (`http://127.0.0.1:18095`) — lekki, lokalny terminal skanujący na stanowisko **portierni**, działający w pełni **offline** (lokalna baza SQLite `terminal.db`, czas odpowiedzi < 5 ms) z automatyczną synchronizacją w tle oraz lokalnym API (`http://127.0.0.1:18095/api/local/...`) do integracji z aplikacją `https://portiernia.org`.

---

## 1. Konfiguracja Keycloak OIDC (`OSM Sosnowa`)

1. Zaloguj się do panelu administracyjnego Keycloak (`https://sso.sosnowa.it`) i wybierz realm **`OSM Sosnowa`**.
2. Przejdź do **Clients &rarr; Create client**:
   - **Client type:** `OpenID Connect`
   - **Client ID:** `wejscia-client`
   - **Client authentication:** `ON` (Confidential)
   - **Standard flow:** `ON`
3. W ustawieniach klienta (`Settings`):
   - **Valid redirect URIs:** `https://wejscia.sosnowa.it/auth/callback`
   - **Valid post logout redirect URIs:** `https://wejscia.sosnowa.it/*`
   - **Web origins:** `https://wejscia.sosnowa.it`
4. Skopiuj **Client Secret** z zakładki **Credentials** i wpisz go do pliku `.env` jako `KEYCLOAK_CLIENT_SECRET`.
5. Utwórz role (jako **Realm roles** lub **Client roles** w `wejscia-client` — aplikacja odczytuje oba miejsca):
   - `wejscia-admin` — pełny dostęp administratora (klasy, wychowawcy, reguły globalne i klasowe, terminale, goście, wszystkie logi).
   - `wejscia-wychowawca` — dostęp ograniczony wyłącznie do przypisanych klas (uczniowie, rodzice, PDF, e-maile, indywidualne godziny, logi klasy).
   - `wejscia-portier` — podgląd na żywo osób aktualnie przebywających w szkole i ostatnich skanów (bez możliwości edycji).
6. Przypisz odpowiednie role kontom nauczycieli, dyrekcji i portierów w Keycloak.

---

## 2. Uruchomienie serwera centralnego (`wejscia-server`) w Dockerze

1. Skopiuj plik konfiguracyjny i uzupełnij zmienne środowiskowe:
   ```bash
   cp .env.example .env
   ```
   Upewnij się, że w `.env` ustawiono m.in. `KEYCLOAK_CLIENT_SECRET`, `SESSION_SECRET` (losowy ciąg min. 32 znaków), dane `SMTP_*` oraz `DEV_BYPASS_AUTH=false`.
2. Przygotuj katalog na bazę danych oraz plik z certyfikatami CA (jeśli Keycloak lub SMTP używa wewnętrznego urzędu certyfikacji):
   ```bash
   mkdir -p data
   cp /etc/ssl/certs/ca-certificates.crt ./ca-bundle.crt
   # (opcjonalnie dopisz swój certyfikat Root CA do ./ca-bundle.crt)
   ```
3. Uruchom kontener:
   ```bash
   docker compose up -d --build
   ```
   Serwer będzie nasłuchiwał na porcie **`8094`** (mapowanie `8094:8080`).

### Przykładowa konfiguracja Reverse Proxy (Apache 2)

```apache
<VirtualHost *:443>
    ServerName wejscia.sosnowa.it

    SSLEngine on
    SSLCertificateFile      /etc/letsencrypt/live/wejscia.sosnowa.it/fullchain.pem
    SSLCertificateKeyFile /etc/letsencrypt/live/wejscia.sosnowa.it/privkey.pem

    ProxyPreserveHost On
    ProxyPass        / http://127.0.0.1:8094/
    ProxyPassReverse / http://127.0.0.1:8094/
</VirtualHost>
```

---

## 3. Instalacja lokalnego terminala (`wejscia-terminal`) na portierni

### Kompilacja pliku wykonywalnego

- **Windows (64-bit):**
  ```powershell
  $env:CGO_ENABLED="0"; $env:GOOS="windows"; $env:GOARCH="amd64"
  go build -ldflags="-s -w" -o wejscia-terminal.exe ./cmd/terminal
  ```
- **Linux (64-bit):**
  ```bash
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o wejscia-terminal ./cmd/terminal
  ```

### Uruchomienie i parowanie (Smart-TV)

1. Na komputerze portierni utwórz plik `.env` obok `wejscia-terminal.exe` (lub ustaw zmienne środowiskowe):
   ```env
   TERMINAL_HOST=127.0.0.1
   TERMINAL_PORT=18095
   TERMINAL_DB_PATH=./terminal.db
   WEJSCIA_SERVER_URL=https://wejscia.sosnowa.it
   ALLOWED_LOCAL_ORIGINS=https://portiernia.org,http://127.0.0.1:8080
   SYNC_INTERVAL_SECONDS=20
   ```
2. Uruchom `wejscia-terminal.exe` (możesz dodać go do Autostartu Windows lub jako usługę `systemd` w Linuxie).
3. Otwórz w przeglądarce adres `http://127.0.0.1:18095` — wyświetli się **6-znakowy kod parowania**.
4. W panelu administratora (`https://wejscia.sosnowa.it/terminale`) wpisz ten kod, nadaj nazwę (np. *Wejście Główne*) i wybierz tryb kierunku (`AUTO`, `IN` lub `OUT`).
5. Po sparowaniu terminal automatycznie pobierze bazę kodów QR i będzie działał nawet w przypadku całkowitego braku internetu (zdarzenia są buforowane w `terminal.db` i wysyłane po przywróceniu połączenia).

---

## 4. Integracja z aplikacją `https://portiernia.org`

`wejscia-terminal` udostępnia lokalne API z obsługą **CORS** oraz **Chrome Private Network Access (PNA)** (`Access-Control-Allow-Private-Network: true`), dzięki czemu strona `https://portiernia.org` może bezpiecznie łączyć się z `http://127.0.0.1:18095`.

### Opcja A: Gotowy widżet (`widget.js`)

Dodaj jedną linijkę w kodzie HTML aplikacji `https://portiernia.org`:

```html
<script src="http://127.0.0.1:18095/api/local/widget.js" defer></script>
```

Widżet automatycznie wykryje obecność lokalnego terminala, wyświetli pigułkę statusu w prawym dolnym rogu, wysuwany panel ostatnich wejść/wyjść oraz powiadomienia dźwiękowe i wizualne (zielone/czerwone toasty) na ekranie portiera.

### Opcja B: Własna integracja przez Server-Sent Events (SSE)

```javascript
async function polaczZTerminalemQR() {
  const BASE = "http://127.0.0.1:18095";
  try {
    const res = await fetch(`${BASE}/api/local/status`);
    if (!res.ok) return;
    const status = await res.json();
    if (status.service !== "wejscia-terminal") return;

    console.log("Wykryto terminal:", status.terminal_name, "Online:", status.online);

    const events = new EventSource(`${BASE}/api/local/events`);
    events.onmessage = (msg) => {
      const event = JSON.parse(msg.data);
      if (event.type === "scan_result" && !event.data.debounced) {
        const d = event.data;
        // d.status: "ALLOWED" | "DENIED"
        // d.message: "WEJŚCIE OK" | "WYJŚCIE OK" | "BRAK DOSTĘPU"
        // d.person_name, d.role_label, d.class_name, d.deny_reason
        console.log("Nowy skan:", d);
      } else if (event.type === "sync_status") {
        console.log("Status synchronizacji:", event.data.online, "Kolejka:", event.data.pending_sync_count);
      }
    };
  } catch (err) {
    // Lokalny terminal nie jest uruchomiony na tym komputerze
  }
}

polaczZTerminalemQR();
```

---

## 5. Rozwój lokalny i testy

Uruchomienie serwera centralnego lokalnie bez Keycloaka:
```bash
DEV_BYPASS_AUTH=true DEV_BYPASS_ROLES=wejscia-admin SERVER_PORT=8094 DB_PATH=./data/dev.db go run ./cmd/server
```

Uruchomienie testów jednostkowych i integracyjnych:
```bash
go test ./...
```
