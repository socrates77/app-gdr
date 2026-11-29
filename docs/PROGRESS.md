# Avanzamento

## Fase 1 – rete in LAN ✅

Obiettivo: un host e due client sulla stessa rete vedono la stessa mappa a
griglia e muovono i propri token; il movimento è validato dall'host. Niente
nebbia, Discord o TLS.

### Cosa è stato fatto

| Package | Contenuto |
| --- | --- |
| `internal/world` | Griglia W×H con celle bloccate, token con proprietario e velocità, versione del mondo. `ApplyMove` valida proprietà (o GM), destinazione libera e distanza con BFS in 8 direzioni senza tagli sugli spigoli. |
| `internal/proto` | Busta JSON `{type, seq, payload}`; `Hello`, `Welcome`, `Intent{MoveToken}`, `Ack`, `Reject` (codici stabili), `EntityUpdate`, `Snapshot`, `SnapshotRequest`, `Ping`/`Pong`. Solo libreria standard. |
| `internal/server` | WebSocket (`coder/websocket`); il `World` lo possiede solo la goroutine di `Run`; coda di uscita per connessione (client lento = scollegato); chiave GM; unica uscita `send`/`viewFor` per il filtro di visibilità. |
| `internal/client` | Connessione, stato locale immutabile letto dalla UI senza lock, intent non bloccanti, eventi `Ack`/`Reject`, ping con latenza, riconnessione con backoff, `SnapshotRequest` sui salti di versione. |
| `internal/ui` | Finestra Ebitengine: griglia, muri, token colorati per giocatore, selezione e movimento con due clic, zoom con la rotella, pan col tasto destro, messaggio a tempo per rifiuti e disconnessioni, barra di stato. |
| `cmd/gdr` | `--host` (server + UI GM collegata via rete), `--no-ui`, `--join host:porta --name`, mappa di prova 20×15. |
| `internal/integration` | Test con server e due client veri su rete in memoria (`net.Pipe`). |

Test (`go test -race ./...`):

- tabella per `world` (movimenti validi e rifiutati, spigoli, spawn), `proto`
  (andata e ritorno, formato sul filo, errori), camera e selezione della UI,
  flag e mappa di prova;
- `server`: ingresso, GM, rifiuti, movimento, messaggi malformati, rientro,
  timeout, e un filtro di visibilità che dimostra che `Welcome`, `Snapshot` ed
  `EntityUpdate` non lasciano passare token nascosti;
- `client`: contro il server vero, caduta di rete e rientro, host finto che
  salta una versione;
- integrazione: due client muovono i propri token, i tentativi sul token
  altrui ricevono `Reject`, gli stati coincidono; chiudendo e riaprendo un
  client si ritrova lo stato corrente.

### Come provarlo a mano (tre finestre)

```sh
go build -o gdr ./cmd/gdr

# Terminale 1: host con la finestra del master (GM)
./gdr --host 127.0.0.1:7777

# Terminale 2 e 3: due giocatori
./gdr --join 127.0.0.1:7777 --name Alice
./gdr --join 127.0.0.1:7777 --name Bob
```

Su più macchine: `./gdr --host :7777` sul PC del master (stampa gli indirizzi
LAN da usare) e `./gdr --join <ip-del-master>:7777 --name ...` sugli altri;
la porta TCP va aperta nel firewall del master.

Cosa verificare:

1. **Stessa mappa.** Le tre finestre mostrano la stessa 20×15 con gli stessi
   muri; Alice e Bob hanno un token ciascuno vicino all'angolo in alto a
   sinistra (anello bianco sul proprio). Il GM non ha token.
2. **Movimento.** In Alice: clic sul proprio token (anello giallo), poi clic
   su una casella a 6 passi o meno → il token si sposta in tutte e tre le
   finestre entro un istante.
3. **Rifiuti.** In Alice: clic sul token di Bob → "Questo token non è tuo".
   Selezionare il proprio token e cliccare su un muro, su una casella oltre
   6 passi (anche aggirando i muri) → messaggio rosso "Movimento rifiutato: ..." e il
   token resta fermo ovunque.
4. **GM.** Nella finestra del master si può selezionare e muovere qualunque
   token, sempre entro la sua velocità.
5. **Vista locale.** Rotella e tasto destro cambiano zoom e posizione solo
   nella finestra in cui li usi; `C` ricentra.
6. **Rientro.** Chiudere la finestra di Bob, muovere il token di Bob dal GM,
   riaprire `./gdr --join 127.0.0.1:7777 --name Bob` → Bob ritrova il proprio
   token nella posizione aggiornata. (Se il processo di Bob è stato ucciso
   in modo brusco, il rientro può richiedere fino a 30 s: il client riprova
   da solo.)
7. **Caduta dell'host.** Chiudere l'host → i client mostrano "Connessione
   persa, riprovo..." e "NON CONNESSO"; riavviandolo rientrano da soli (con
   una partita nuova, perché non c'è ancora persistenza).

### Cosa resta aperto

- **Verifica visiva della UI.** Le finestre sono state avviate e collegate
  (log e client di prova), ma clic, zoom e pan non sono stati verificati a
  vista durante lo sviluppo: vanno provati con la procedura sopra.
- **Nomi sui token.** Le etichette mostrano l'ID del proprietario (`p1`,
  `p2`) perché il protocollo non trasmette i nomi degli altri giocatori.
- **Sicurezza.** Connessione in chiaro e identità basata sul nome: chiunque
  sulla rete può entrare o prendere il posto di un giocatore scollegato.
  Ticket, token di sessione e TLS con pinning sono previsti in Fase 3.
- **Limiti di frequenza** per connessione (richiesti dal documento): non
  ancora implementati.
- **Versioni con la nebbia (Fase 2).** Quando il filtro nasconderà degli
  aggiornamenti, la versione globale farà vedere dei salti ai client: va
  deciso se numerare le versioni per giocatore o rendere i delta autonomi.
- **Strumenti del master.** Non si possono ancora aggiungere o togliere token,
  modificare la mappa o caricarne un'altra; i token dei giocatori scollegati
  restano sulla mappa.
- **Aiuti alla UI.** Nessuna anteprima delle caselle raggiungibili; testo con
  il font di debug di Ebitengine (`ebitenui` non ancora usato).
- **Persistenza.** Lo stato vive solo in memoria: chiudendo l'host la partita
  si perde.
