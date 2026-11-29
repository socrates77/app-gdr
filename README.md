# GdR – mappe interattive con nebbia di guerra

App desktop in Go per giocare di ruolo su mappe a griglia. Il master avvia
l'app in modalità **host** e fa da server autoritativo; i giocatori la
avviano in modalità **client** e si collegano direttamente all'host.
Discord (dalla Fase 3) servirà solo per l'ingresso nella sessione e per la
voce: lo stato di gioco viaggia sempre sul collegamento diretto host↔client.

> **Stato:** Fase 1 – rete in LAN completata. Prova a mano, punti aperti e
> avanzamento in [`docs/PROGRESS.md`](docs/PROGRESS.md); prossima: Fase 2 –
> nebbia (vedi [Roadmap](#roadmap)).

## Principi

- **Server autoritativo.** Il client propone azioni (`Intent`); solo l'host
  le valida e cambia lo stato.
- **Nessun dato nascosto esce dall'host.** Tutto ciò che va a un giocatore
  passa da un unico filtro di visibilità; dalla Fase 2 è la nebbia di guerra.
- **Un solo binario** (`gdr`) con le modalità `--host` e `--join`. La UI del
  master si collega al server locale via rete come un client con ruolo GM.
- **Vista locale libera.** Zoom e pan vivono solo sul client e non toccano lo
  stato condiviso.

## Requisiti

- Go 1.25 o successivo (richiesto da Ebitengine v2.10).
- Per la UI (Ebitengine): su macOS e Windows nessun requisito aggiuntivo; su
  Linux servono le librerie di sviluppo X11/OpenGL (vedi la
  [guida di Ebitengine](https://ebitengine.org/en/documents/install.html)).

## Compilare e provare

```sh
go build -o gdr ./cmd/gdr
```

```sh
# Master: avvia server e UI GM sulla porta 7777 (tutte le interfacce).
# All'avvio stampa gli indirizzi LAN da comunicare ai giocatori.
./gdr --host :7777

# Giocatori, sulla stessa rete
./gdr --join 192.168.1.10:7777 --name Alice
./gdr --join 192.168.1.10:7777 --name Bob
```

| Opzione | Significato |
| --- | --- |
| `--host indirizzo` | avvia l'host in ascolto (es. `:7777`, `127.0.0.1:7777`) |
| `--join host:porta` | collegati a un host |
| `--name nome` | nome del giocatore; obbligatorio con `--join`, con `--host` è il nome del master (predefinito `Master`) |
| `--no-ui` | con `--host`: solo server, senza finestra del master |
| `--log livello` | `debug`, `info` (predefinito), `warn`, `error` |

Mappa di prova: 20×15 con alcuni muri; ogni giocatore che entra per la prima
volta riceve un token vicino al punto di partenza (velocità 6 caselle).
Se l'host è su un'altra macchina, va aperta la porta TCP nel firewall.

Comandi della mappa:

| Azione | Comando |
| --- | --- |
| selezionare un proprio token | clic sinistro sul token (il GM può selezionare tutti) |
| proporre un movimento | clic sinistro sulla casella di destinazione |
| annullare la selezione | Esc, oppure clic di nuovo sul token |
| zoom | rotella |
| pan | tasto destro trascinato |
| ricentrare la mappa | C |

## Sviluppo

Prima di ogni commit:

```sh
gofmt -l .                # non deve stampare nulla
go vet ./...
go test -race ./...
```

Convenzioni (dettagli in `CLAUDE.md`): codice di dominio in `internal/`;
`world`, `fog` e `proto` restano logica pura senza rete, UI o Discord; lo
stato del `World` lo possiede una sola goroutine; errori con `%w`, log con
`log/slog`, nessun segreto nel codice o nei log. Commit e commenti in
italiano, identificatori in inglese.

## Struttura

```text
cmd/gdr/            main: flag --host / --join
internal/world/     mappa a griglia, token, regole di movimento (BFS)
internal/proto/     busta JSON e messaggi host↔client
internal/server/    WebSocket, loop che possiede il World, hub, filtro di visibilità
internal/client/    connessione, stato locale immutabile, riconnessione con backoff
internal/ui/        finestra Ebitengine: griglia, token, selezione, zoom e pan
internal/integration/ test di integrazione host+client su rete in memoria
docs/               architettura e avanzamento
```

Package previsti nelle fasi successive: `fog` (nebbia), `bridge` (Discord),
`store` (salvataggi), `netutil` (UPnP, certificati).

## Protocollo (Fase 1)

WebSocket in chiaro, messaggi JSON in una busta `{"type", "seq", "payload"}`.
`seq` è il contatore di chi invia; `Ack` e `Reject` rimandano con `ref` al
`seq` dell'intent.

| Direzione | Messaggio | Contenuto |
| --- | --- | --- |
| C → H | `hello` | versione protocollo, nome, chiave GM (solo UI del master) |
| H → C | `welcome` | ID giocatore, ruolo, token controllati, snapshot |
| C → H | `intent` | `move_token`: token e casella di destinazione |
| H → C | `ack` / `reject` | esito dell'intent; `reject` ha `code` e `reason` |
| H → C | `entity_update` | nuovo stato di un token e versione del mondo |
| C → H | `snapshot_request` | richiesta di uno snapshot completo |
| H → C | `snapshot` | dimensioni, celle bloccate, token, versione |
| H ↔ C | `ping` / `pong` | keepalive |

Regole di movimento: 8 direzioni, ogni passo costa 1, le diagonali non
tagliano gli spigoli delle celle bloccate; gli altri token non bloccano il
passaggio, solo la destinazione. Un giocatore muove solo i propri token, il
GM tutti; la velocità vale per entrambi.

Identità in Fase 1: il nome. Rientrando con lo stesso nome si ritrovano lo
stesso giocatore e lo stesso token; due connessioni attive con lo stesso nome
non sono ammesse. Dalla Fase 3 il nome sarà sostituito da ticket firmati
consegnati via Discord.

## Roadmap

1. **Rete in LAN** – host e client, mappa a griglia, token, movimento
   autoritativo, connessione manuale con indirizzo.
2. **Nebbia** – muri e porte, shadowcasting, Visible/Explored, chunk,
   rivelazione manuale, "vedi come giocatore".
3. **Discord** – bot incorporato, bottone Unisciti, ticket, schema `gdr://`,
   canale vocale, UPnP, TLS con pinning.
4. **Rifinitura** – luci e scurovisione, tiri su Discord, salvataggi,
   relay o bot centrale.

Il documento di riferimento per il design è
[`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md).

## Sicurezza

In Fase 1 la connessione è **in chiaro e senza autenticazione** (solo nome):
usala solo su una rete fidata. TLS con pinning del certificato e ticket
firmati arrivano in Fase 3.
