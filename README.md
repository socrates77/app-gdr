# GdR – mappe interattive con nebbia di guerra

App desktop in Go per giocare di ruolo su mappe a griglia. Il master avvia
l'app in modalità **host** e fa da server autoritativo; i giocatori la
avviano in modalità **client** e si collegano direttamente all'host.
Discord serve solo per l'ingresso nella sessione e per la voce: lo stato di
gioco viaggia sempre sul collegamento diretto host↔client, cifrato.

> **Stato:** versione 0.3.0, Fase 3 – Discord completata. Prova a mano, punti
> aperti e avanzamento in [`docs/PROGRESS.md`](docs/PROGRESS.md); modifiche
> versione per versione in [`CHANGELOG.md`](CHANGELOG.md); prossima: Fase 4 –
> rifinitura (vedi [Roadmap](#roadmap)).

## Principi

- **Server autoritativo.** Il client propone azioni (`Intent`); solo l'host
  le valida e cambia lo stato.
- **Nessun dato nascosto esce dall'host.** Tutto ciò che va a un giocatore
  passa da un unico filtro di visibilità, la nebbia di guerra calcolata
  sull'host: il client non riceve mai la mappa completa.
- **Un solo binario** (`gdr`) con le modalità `--host` e `--join`. La UI del
  master si collega al server locale via rete come un client con ruolo GM.
- **Vista locale libera.** Zoom e pan vivono solo sul client e non toccano lo
  stato condiviso.

## Requisiti

- Go 1.25 o successivo (richiesto da Ebitengine v2.10).
- Per la UI (Ebitengine): su macOS e Windows nessun requisito aggiuntivo; su
  Linux servono le librerie di sviluppo X11/OpenGL (vedi la
  [guida di Ebitengine](https://ebitengine.org/en/documents/install.html)).

## Scaricare

Ogni versione ha la sua pagina nelle
[Release](https://github.com/socrates77/app-gdr/releases) del repository, con
due archivi:

- `gdr-X.Y.Z-macos-universal.zip`: eseguibile per Mac, Intel e Apple Silicon;
- `gdr-X.Y.Z-windows-amd64.zip`: eseguibile per Windows a 64 bit;

e il file `SHA256SUMS.txt` per verificarli (`shasum -a 256 -c SHA256SUMS.txt`).

Gli eseguibili non sono ancora firmati, quindi il sistema li blocca al primo
avvio:

- **macOS:** dopo aver estratto l'archivio, `xattr -d com.apple.quarantine gdr`
  nel Terminale (oppure Impostazioni di Sistema → Privacy e sicurezza → "Apri
  comunque");
- **Windows:** nella finestra di SmartScreen, "Ulteriori informazioni" →
  "Esegui comunque".

Si avviano da terminale con le opzioni descritte sotto (`./gdr --host :7777`,
`gdr.exe --join ...`).

Per aprire le partite con un clic sui link d'invito `gdr://`, una volta sola
(rifallo se sposti l'eseguibile):

```sh
gdr.exe --register-scheme     # Windows
./gdr --register-scheme       # Linux
```

Su macOS la registrazione arriverà con il pacchetto `.app` (Fase 4): per ora
l'invito si apre da Terminale, `./gdr "gdr://join?…"` (con le virgolette).

## Giocare con Discord

Il master prepara una volta un bot Discord seguendo
[docs/DISCORD.md](docs/DISCORD.md), poi lo configura:

```sh
./gdr --discord-setup
```

Da lì in poi, a ogni `./gdr --host :7777` il bot pubblica nel canale scelto
il bottone **Unisciti** e crea il canale vocale. Un giocatore preme il
bottone, riceve in privato il link d'invito e lo apre (Win+R su Windows,
`xdg-open` su Linux, `./gdr "…"` dal Terminale su Mac). La prima volta il
master deve approvarlo con il bottone **Approva**.

## Compilare e provare

```sh
go build -o gdr ./cmd/gdr
```

```sh
# Master: avvia server e UI GM sulla porta 7777 (tutte le interfacce).
# Senza bot Discord, gli inviti si creano dal terminale: scrivi il nome di
# un giocatore e premi Invio, l'host stampa il suo link.
./gdr --host :7777 --dev-invites

# Giocatore: apre il link ricevuto (o ci clicca, se lo schema è registrato)
./gdr "gdr://join?addr=…&fp=…&ticket=…"
```

Il link vale 10 minuti e una volta sola; per rientrare dopo una
disconnessione basta la finestra già aperta, che usa il token di sessione.
In alternativa, solo per le prove in LAN, `--dev-name-join` fa entrare col
nome:

```sh
./gdr --host :7777 --dev-name-join
./gdr --join 192.168.1.10:7777 --fp <impronta> --name Alice
```

| Opzione | Significato |
| --- | --- |
| `--host indirizzo` | avvia l'host in ascolto (es. `:7777`, `127.0.0.1:7777`) |
| `--join host:porta` | collegati a un host |
| `--fp impronta` | impronta del certificato dell'host, obbligatoria con `--join`: il client accetta solo quell'host |
| `--name nome` | nome del giocatore; obbligatorio con `--join`, con `--host` è il nome del master (predefinito `Master`) |
| `--no-ui` | con `--host`: solo server, senza finestra del master |
| `--public host:porta` | con `--host`: indirizzo pubblico da mettere negli inviti, se hai aperto la porta a mano sul router (va bene anche un nome DNS) |
| `--no-upnp` | con `--host`: non aprire la porta sul router con UPnP |
| `--dev-invites` | con `--host`: crea un link d'invito per ogni nome scritto nel terminale. Per le prove senza Discord: chi ha il link entra |
| `--dev-name-join` | con `--host`: ammette i giocatori col solo nome, senza invito. Solo per sviluppo e prove: chiunque raggiunga l'host può entrare al posto di un altro |
| `--log livello` | `debug`, `info` (predefinito), `warn`, `error` |
| `--version` | stampa la versione ed esce |
| `gdr://join?…` | apre l'invito (unico argomento, eventualmente dopo `--log`): indirizzi dell'host, impronta e ticket sono nel link |
| `--discord-setup` | configura il bot Discord (token nel portachiavi, server, canale, master) ed esce |
| `--register-scheme` / `--unregister-scheme` | associa i link `gdr://` a questo eseguibile, o toglie l'associazione (Windows, Linux) |

Mappa di prova: 20×15 con cinque stanze e porte (chiuse, una aperta, una
chiusa a chiave); ogni giocatore che entra per la prima volta riceve un token
nella sala di partenza (velocità 6 caselle, visione 12). Ogni giocatore vede
solo ciò che vedono i suoi token e ricorda, scurite, le zone già esplorate.
Se l'host è su un'altra macchina, va aperta la porta TCP nel firewall.

Comandi della mappa:

| Azione | Comando |
| --- | --- |
| selezionare un proprio token | clic sinistro sul token (il GM può selezionare tutti) |
| proporre un movimento | clic sinistro sulla casella di destinazione |
| aprire o chiudere una porta | clic sinistro sulla porta (serve un proprio token accanto) |
| annullare la selezione | Esc, oppure clic di nuovo sul token |
| zoom | rotella |
| pan | tasto destro trascinato |
| ricentrare la mappa | C |

Comandi in più del master:

| Azione | Comando |
| --- | --- |
| chiudere a chiave / togliere la chiave | Maiusc + clic sulla porta |
| rivelare caselle ai giocatori | R, poi trascinare |
| richiuderle (spariscono anche dalla memoria) | X, poi trascinare |
| nuovo PNG nascosto | N, poi clic sulla casella |
| nascondere / mostrare il token selezionato | H |
| vedere la mappa come un giocatore | V (a giro: p1, p2, …, tutto) |
| tornare alla selezione | S o Esc |

## Sviluppo

Prima di ogni commit:

```sh
gofmt -l .                # non deve stampare nulla
go vet ./...
go test -race ./...
```

Versioni: [Semantic Versioning](https://semver.org/lang/it/), modifiche in
`CHANGELOG.md` secondo [Keep a Changelog](https://keepachangelog.com/it-IT/1.1.0/).
Ogni passo aggiunge le sue voci sotto `Unreleased`; a fine fase diventano una
nuova versione, con un tag `vX.Y.Z`. La versione del binario è in
`cmd/gdr/version.go` (con suffisso `-dev` tra un rilascio e l'altro).

Rilasciare una versione:

1. sul branch di fine fase: in `CHANGELOG.md` la sezione `Unreleased` diventa
   `## [X.Y.Z] - AAAA-MM-GG`, con una nuova `Unreleased` vuota sopra e i link
   di confronto aggiornati in fondo; `version.go` passa a `X.Y.Z`;
2. merge in `main` e pubblicazione, come per ogni passo;
3. `git tag -a vX.Y.Z -m "X.Y.Z – ..."` sul merge e `git push origin vX.Y.Z`:
   la GitHub Action `Rilascio` (`.github/workflows/release.yml`), su un
   runner Linux, esegue i controlli, costruisce gli eseguibili per macOS e
   Windows (senza cgo, uniti in un eseguibile universale per Mac con
   `internal/tools/makefat`) e crea la release; se manca la sezione della
   versione nel changelog, si ferma;
4. `version.go` passa alla prossima versione con `-dev`.

L'action si può avviare anche a mano su un tag esistente (Actions → Rilascio
→ Run workflow), per creare o rifare la sua release; per i tag vecchi c'è
l'opzione di saltare i test (`v0.2.0` ha un test che a volte fallisce,
corretto dopo).

Convenzioni (dettagli in `CLAUDE.md`): codice di dominio in `internal/`;
`world`, `fog` e `proto` restano logica pura senza rete, UI o Discord; lo
stato del `World` lo possiede una sola goroutine; errori con `%w`, log con
`log/slog`, nessun segreto nel codice o nei log. Commit e commenti in
italiano, identificatori in inglese.

## Struttura

```text
cmd/gdr/            main: flag --host / --join
internal/world/     mappa a griglia, muri e porte sui bordi, token, regole di movimento
internal/fog/       nebbia: shadowcasting, Visible/Explored, memoria dei bordi
internal/proto/     busta JSON e messaggi host↔client
internal/server/    WebSocket, loop che possiede il World, vista per connessione, filtro
internal/client/    connessione, stato locale immutabile, riconnessione con backoff
internal/ui/        finestra Ebitengine: nebbia, muri, porte, token, strumenti del master
internal/netutil/   certificato TLS di sessione e pinning dell'impronta
internal/integration/ test di integrazione host+client su rete in memoria
internal/tools/     strumenti di sviluppo (makefat: eseguibile universale per Mac)
docs/               architettura e avanzamento
.github/            action di rilascio e script per le note dal changelog
```

Package previsti nelle fasi successive: `bridge` (Discord), `store`
(salvataggi); `netutil` si allargherà a UPnP e indirizzi candidati.

## Protocollo

WebSocket su TLS 1.3 (`wss://host:porta/ws`) con certificato autofirmato di
sessione: il client verifica solo l'impronta SHA-256 (pinning). Messaggi JSON in una busta `{"type", "seq", "payload"}`.
`seq` è il contatore di chi invia; `Ack` e `Reject` rimandano con `ref` al
`seq` dell'intent.

| Direzione | Messaggio | Contenuto |
| --- | --- | --- |
| C → H | `hello` | versione protocollo e una credenziale: `ticket` (invito), `session` (rientro), oppure `name` (UI del master con chiave GM, o ingresso di sviluppo) |
| H → C | `welcome` | ID giocatore, nome, ruolo, token controllati, token di sessione, snapshot |
| C → H | `intent` | una sola azione: `move_token`, `open_door`, `close_door`; per il master `lock_door`, `reveal_cells`, `create_token`, `set_hidden`, `view_as` |
| H → C | `ack` / `reject` | esito dell'intent; `reject` ha `code` e `reason` |
| H → C | `vision_delta` | caselle diventate visibili, non più visibili, dimenticate |
| H → C | `reveal_chunks` | terreno appena scoperto e bordi cambiati, per chunk 16×16 |
| H → C | `entity_enter` / `entity_update` / `entity_leave` | token che entrano, cambiano o escono dal campo visivo |
| C → H | `snapshot_request` | richiesta di uno snapshot completo |
| H → C | `snapshot` | vista completa già filtrata: caselle visibili ed esplorate, bloccate, bordi, token |
| H ↔ C | `ping` / `pong` | keepalive |

Gli insiemi di caselle viaggiano come tratti orizzontali `[x, y, n]`. Ogni
messaggio di stato porta la versione della vista del destinatario: un salto
fa chiedere uno snapshot.

Regole di movimento: 8 direzioni, ogni passo costa 1; muri e porte chiuse
non si attraversano e le diagonali non tagliano gli spigoli; gli altri token
non bloccano il passaggio, solo la destinazione. Un giocatore muove solo i
propri token e solo verso caselle che ha esplorato; il GM muove tutti i token;
la velocità vale per entrambi.

Identità: un ticket firmato dall'host (Ed25519, monouso, valido 10 minuti,
legato alla sessione e all'ID Discord) fa entrare il giocatore e gli dà un
token di sessione per rientrare dopo una disconnessione. Rientrando si
ritrovano lo stesso giocatore e lo stesso token; due connessioni attive per
lo stesso giocatore non sono ammesse: chi entra di nuovo con un invito o con il
token subentra, e la finestra vecchia si chiude. Con `--dev-name-join`
l'identità è il nome e non si subentra.

## Roadmap

1. **Rete in LAN** ✅ – host e client, mappa a griglia, token, movimento
   autoritativo, connessione manuale con indirizzo.
2. **Nebbia** ✅ – muri e porte, shadowcasting, Visible/Explored, chunk,
   rivelazione manuale, "vedi come giocatore".
3. **Discord** ✅ – bot incorporato, bottone Unisciti, ticket, schema `gdr://`,
   canale vocale, UPnP, TLS con pinning.
4. **Rifinitura** – luci e scurovisione, sfondi per chunk, note e trappole,
   tiri su Discord, salvataggi, relay o bot centrale.

Il documento di riferimento per il design è
[`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md).

## Sicurezza

La connessione è cifrata con TLS 1.3 e il client accetta solo il
certificato con l'impronta scritta nell'invito: nessuno sulla rete può
leggere o alterare il traffico, né fingersi l'host. Si entra con un ticket
firmato dall'host, monouso e valido 10 minuti, poi con un token di sessione;
il link d'invito non va condiviso, perché chi lo apre entra al posto del
giocatore. Il token del bot Discord sta nel portachiavi del sistema. Ogni
connessione ha un limite di frequenza dei messaggi.

Le opzioni `--dev-name-join` e `--dev-invites` sono solo per le prove: con
la prima chiunque raggiunga l'host può entrare al posto di un altro.
