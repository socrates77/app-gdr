# Avanzamento

## Fase 4 – rifinitura (in corso)

Obiettivo: le funzioni rimandate dalle fasi precedenti (luci, sfondi, note
e trappole, salvataggi) e quello che serve per usare l'app fuori dalle prove
(incolla invito, tiri su Discord, pacchetto per macOS). Versione in
preparazione: `0.4.0`.

### Piano dei passi

Un branch per passo, nell'ordine:

1. `fase4/versione` – versione `0.4.0-dev` e questo piano.
2. `fase4/salvataggi` – salvataggi di campagna in `internal/store`: mappa,
   token e nebbia di ogni giocatore.
3. `fase4/luci` – luci con raggio, zone buie e scurovisione.
4. `fase4/note-trappole` – note e trappole visibili solo al master.
5. `fase4/ultimo-visto` – token "ultimo visto" sulle caselle esplorate.
6. `fase4/sfondi-chunk` – immagini di sfondo per chunk, spedite solo quando
   il chunk è scoperto, con cache sul client.
7. `fase4/strumenti-master` – togliere token, velocità e visione dei PNG,
   caricare mappe.
8. `fase4/incolla-invito` – campo nell'app per incollare il link `gdr://`.
9. `fase4/tiri-discord` – tiri di dado sull'host, pubblicati dal bot; i tiri
   nascosti del master restano sull'host.
10. `fase4/limiti-ip` – limiti per indirizzo sui tentativi di connessione.
11. `fase4/font` – font della UI con le lettere accentate.
12. `fase4/relay-valutazione` – documento di valutazione su relay o bot
    centrale e Discord Social SDK.
13. `fase4/macos-app` – pacchetto `.app` con `Info.plist` e schema `gdr://`
    su macOS.
14. `fase4/rilascio` – PROGRESS, CHANGELOG `0.4.0` e tag.

Le scelte che si discostano da `docs/ARCHITECTURE.md` (formato dei
salvataggi, nuove dipendenze, firma del pacchetto per macOS) si decidono
all'inizio del passo che le riguarda.

## Fase 3 – Discord ✅

Obiettivo: un giocatore entra con il bottone **Unisciti** su Discord e un
link d'invito, su una connessione cifrata e verificata; l'host si fa
raggiungere da Internet da solo quando il router lo permette. Discord serve
solo per l'ingresso e la voce, mai per lo stato di gioco.

### Cosa è stato fatto

| Package | Contenuto |
| --- | --- |
| `internal/netutil` | Certificato di sessione ECDSA autofirmato e pinning dell'impronta SHA-256 (TLS 1.3); link `gdr://join?addr=…&fp=…&ticket=…`; indirizzi candidati (IPv6 globali, pubblici, LAN); porta sul router con UPnP IGD (`goupnp`), rinnovata e richiusa all'uscita, scartata con doppio NAT o CGNAT. |
| `internal/proto` | Protocollo versione 2: `Hello` con ticket, token di sessione o nome; `Welcome` con nome e token di sessione; nome sui token; codici `bad_ticket`, `bad_session`, `rate_limited`; motivo di chiusura `replaced`. |
| `internal/server` | Ticket Ed25519 monouso (10 minuti, legati a sessione e utente); token di sessione (solo hash sull'host, 24 ore dall'ultimo ingresso); identità per ID Discord, mai inviata ai client; subentro della connessione nuova sulla vecchia; ingresso col nome solo con `AllowNameJoin`; limite di frequenza per connessione. |
| `internal/client` | TLS con pinning; prova di tutti gli indirizzi in parallelo; ticket, poi token di sessione per i rientri; errori definitivi (impronta sbagliata ovunque, ticket o sessione non validi, subentro). |
| `internal/bridge` | Interfaccia `Bridge` e `Run`, che a ogni richiesta risponde con un link (indirizzi correnti, impronta, ticket nuovo); `Console` per gli inviti dal terminale. |
| `internal/bridge/discordbot` | Bot `discordgo` (solo intent `Guilds`): sessione con Unisciti, canale vocale, invito in un messaggio effimero da copiare, approvazione del master per i nuovi (ricordata in `discord.json`), 10 secondi tra due richieste dello stesso utente. |
| `internal/ui` | Nomi dei giocatori sui token. |
| `cmd/gdr` | Host su TLS; link come argomento; `--register-scheme`/`--unregister-scheme` (Windows, Linux); `--public`, `--no-upnp`; `--discord-setup` (token nel portachiavi); `--dev-invites`, `--dev-name-join`. |
| `docs/DISCORD.md` | Guida per creare applicazione e bot e configurarli. |

Test (`go test -race ./...`):

- `netutil`: certificato e impronta, pinning giusto e sbagliato, link
  (andata e ritorno, 20 casi di link non validi, ticket mai negli errori),
  UPnP con un router finto (rinnovi, ripiego permanente, chiusura, doppio
  NAT), indirizzi candidati;
- `server`: ticket (firma, scadenza, riuso, sessione sbagliata), token di
  sessione (rientro, revoca, scadenza), subentro, ingresso col nome
  disattivato, nomi sui token solo se visibili, nessun segreto nei log,
  limite di frequenza (rifiuto e chiusura);
- `client`: TLS con impronta giusta e sbagliata, indirizzi in parallelo
  con indirizzi morti, ticket poi sessione, ticket usato definitivo, seconda
  finestra che chiude la prima;
- `bridge` e `discordbot`: `Run` con un bridge finto, console, bot con
  un'API Discord finta (Unisciti, approvazione solo del master, rifiuto,
  bottoni vecchi, intervallo tra richieste, menzioni bloccate, chiusura),
  configurazione su file, URL con il token dell'interazione tolto dagli
  errori;
- `cmd/gdr`: dal nome nel terminale al link al giocatore che entra, su un
  host TLS vero; registrazione dello schema (file `.desktop` verificato in
  un container Linux); controlli di `--discord-setup` con un'API finta.

### Come provarlo a mano

```sh
go build -o gdr ./cmd/gdr
```

**Con Discord** (una volta: [docs/DISCORD.md](DISCORD.md), poi
`./gdr --discord-setup`):

1. `./gdr --host :7777`: nel canale compare "Sessione aperta" con
   **Unisciti** e nasce il canale vocale; nel log, "bot Discord collegato".
2. Il master preme **Unisciti**: riceve, visibile solo a lui, il link da
   copiare. Un secondo clic entro 10 secondi: "aspetta qualche secondo".
3. Con un altro account, **Unisciti**: nel canale "X chiede di entrare" con
   Approva e Rifiuta. Il secondo account non può premerli; il master
   approva, il giocatore preme di nuovo e riceve il link.
4. Il giocatore apre il link (Win+R su Windows dopo
   `gdr --register-scheme`, `xdg-open` su Linux, `./gdr "…"` su Mac) ed
   entra col suo nome Discord sul token. Riaprendo lo stesso link: rifiutato
   (monouso).
5. Chiudendo l'host il bottone sparisce e il canale vocale viene cancellato;
   riavviandolo, il giocatore approvato entra senza nuova approvazione.

**Senza Discord:** `./gdr --host :7777 --dev-invites`, poi scrivere un nome
nel terminale e premere Invio: l'host stampa il link.

**Altre prove:**

- **Subentro.** Aprire un secondo invito per lo stesso nome: la prima
  finestra si chiude e la seconda ritrova il token.
- **Rientro.** Staccare la rete del giocatore per qualche secondo: il client
  rientra da solo con il token di sessione.
- **UPnP.** Nel log dell'host: "porta aperta sul router con UPnP" e
  l'indirizzo pubblico, oppure il motivo; dopo Ctrl+C la regola sparisce
  dalla pagina UPnP del router. Da fuori casa (per esempio da un telefono
  in hotspot) il link deve funzionare.
- **Pinning.** `./gdr --join <host>:7777 --fp <impronta sbagliata> --name X`
  si ferma subito con "impronta del certificato diversa".

### Cosa resta aperto

- **Link non cliccabili su Discord.** Discord rende cliccabili solo i link
  http(s): l'invito si copia. In Fase 4 arriva nell'app un campo "incolla
  invito".
- **macOS.** Schema `gdr://` non registrato (serve il pacchetto `.app`
  firmato, Fase 4); eseguibili non firmati.
- **Verifiche su macchine vere.** La registrazione su Windows non è stata
  provata su un PC Windows; UPnP non è stato provato su router diversi da
  quello del master. NAT-PMP non c'è.
- **NAT rigido.** Con doppio NAT o CGNAT da fuori non si entra: serve
  IPv6, il port forwarding a mano (`--public`) o il relay previsto in Fase 4.
- **Limiti per indirizzo** sui tentativi di connessione: non ci sono (il
  limite di frequenza vale per connessione già aperta).
- **Ticket e riavvio dell'host.** La chiave dei ticket e i token di
  sessione si perdono a ogni riavvio: i giocatori rientrano con un nuovo
  Unisciti. Arriverà con la persistenza.
- **Dalle fasi precedenti, ancora aperti:** percorso calcolato sulla mappa
  vera, visione di gruppo senza opzione da riga di comando, prestazioni su
  mappe grandi, strumenti del master mancanti, persistenza, font della UI
  (i nomi con lettere accentate possono vedersi male).

## Fase 2 – nebbia ✅

Obiettivo: ogni giocatore vede solo ciò che vedono i suoi token o che ha già
esplorato; muri e porte sui bordi delle caselle; strumenti del master per
rivelare zone, gestire PNG nascosti e guardare la mappa come un giocatore.
Nessun dato nascosto lascia l'host.

### Cosa è stato fatto

| Package | Contenuto |
| --- | --- |
| `internal/world` | Muri e porte (chiusa, aperta, chiusa a chiave) sui bordi; movimento che non attraversa bordi chiusi e non taglia spigoli; regole delle porte (giocatore accanto, chiave solo al GM); PNG (`npc-N`) e token nascosti; visione dei token; mappe testuali a risoluzione doppia (`ParseMap`). |
| `internal/fog` | Shadowcasting simmetrico su griglia fine (4 punti per casella); per giocatore `Visible`, `Explored` e memoria dei bordi nell'ultimo stato visto; delta; rivelazione e richiusura manuale; visione di gruppo. |
| `internal/proto` | `VisionDelta`, `RevealChunks`, `EntityEnter`/`Leave`; Snapshot filtrato; intent `OpenDoor`, `CloseDoor`, `LockDoor`, `RevealCells`, `CreateToken`, `SetHidden`, `ViewAs`; aree a tratti con limiti in decodifica. |
| `internal/server` | Vista per connessione e invio delle sole differenze; versioni per vista; `checkLeak` come seconda difesa in `viewFor`; risposte che non rivelano niente; "vedi come" per il GM. |
| `internal/client` | Caselle sconosciute/esplorate/visibili, terreno e bordi noti; nuove azioni su porte e del GM. |
| `internal/ui` | Tre toni, muri e porte, clic sulle porte, strumenti del master (pennelli, PNG, nascondi, vedi come). |
| `cmd/gdr` | Mappa di prova 20×15 con cinque stanze e porte nei tre stati. |

Test (`go test -race ./...`):

- `fog`: tabella su stanze, porte, colonne e raggio; simmetria e stanze
  sigillate su mappe casuali; delta, rivelazione, richiusura, memoria dei
  bordi;
- `server`: stanze separate, PNG nascosto, porte, rivelazione, vedi come, e un
  **test a oracolo**: su mappe casuali il GM e due giocatori fanno azioni a
  caso e, dopo ognuna, lo stato ricostruito da ogni client dai soli messaggi
  ricevuti deve coincidere con quello atteso dalla nebbia (calcolato su una
  copia del mondo fuori dal server); provato anche su 16.000 azioni, e
  verificato che scopre una fuga inserita apposta;
- `client`: applicazione dei messaggi e immutabilità dello stato; porte, PNG,
  rivelazione e vedi come contro il server vero;
- `ui`: bordo sotto il cursore, azioni sulle porte, pennello, colori;
- integrazione: due giocatori in stanze separate non si vedono finché la
  porta è chiusa, si vedono a vicenda quando si apre, e richiusa ricordano la
  stanza.

### Come provarlo a mano (tre finestre)

```sh
go build -o gdr ./cmd/gdr
./gdr --host 127.0.0.1:7777            # master
./gdr --join 127.0.0.1:7777 --name Alice
./gdr --join 127.0.0.1:7777 --name Bob
```

La mappa: la sala di partenza (in alto a sinistra) ha una porta chiusa a
est, verso la stanza centrale, e una a sud, verso la stanza del tavolo; dalla
stanza centrale una porta porta a quella lontana (est) e un'altra al salone in
basso; il salone ha una porta aperta verso la stanza del tavolo e una chiusa a
chiave verso la stanza lontana.

1. **Nebbia iniziale.** Alice e Bob vedono solo la sala di partenza, il resto
   è nero; il master vede tutta la mappa.
2. **Porte.** Alice porta il suo token accanto alla porta est (casella in
   fondo a destra della sala, terza riga) e clicca sulla linea marrone: la
   porta si apre (restano gli stipiti) e compare la stanza centrale. Cliccando
   di nuovo si chiude: la stanza resta scurita (esplorata). Cliccando una
   porta da lontano: "nessun tuo token accanto alla porta".
3. **Stanze separate.** Bob apre la porta sud ed entra nella stanza del
   tavolo; Alice va nella stanza centrale; si richiudono le porte. Ora non si
   vedono: i movimenti di Bob non compaiono da Alice e viceversa. Le due
   stanze comunicano solo attraverso il salone: Bob vede il salone dalla
   porta aperta della sua stanza, Alice ci arriva aprendo la porta sud della
   stanza centrale; quando entrambi lo vedono, si vedono a vicenda.
4. **PNG nascosto.** Il master preme `N` e clicca una casella nella stanza di
   Alice: il PNG compare semitrasparente con "(n)" solo per il master. `S`,
   selezione del PNG, `H`: Alice lo vede comparire; `H` di nuovo: sparisce.
5. **Chiave.** Il master fa Maiusc+clic su una porta: diventa rossa; Alice
   cliccandola riceve "La porta è chiusa a chiave".
6. **Pennello.** Il master preme `R` e trascina sul salone: i giocatori lo
   vedono (tinta blu per il master); `X` e trascinando sulle stesse caselle,
   per i giocatori tornano nere.
7. **Vedi come.** Il master preme `V`: banner "VISTA DI p1" e la mappa come la
   vede Alice; `V` ancora per Bob, poi di nuovo la vista completa.
8. **Rientro.** Chiudere e riaprire Alice: ritrova le stanze esplorate e le
   porte come le aveva viste.

### Cosa resta aperto

- **Verifica visiva della UI.** Le finestre sono state avviate e collegate,
  ma disegno, clic e strumenti non sono stati verificati a vista: vanno
  provati con la procedura sopra.
- **Percorso sulla mappa vera.** La lunghezza del movimento si calcola sulla
  mappa reale: tentando movimenti verso caselle esplorate, un giocatore
  potrebbe dedurre muri in zone mai viste dai passi accettati. Correzione
  possibile: cercare il percorso solo tra le caselle che il giocatore
  conosce.
- **Prestazioni.** Ogni modifica ricalcola il campo visivo di tutti i token e
  confronta tutti i bordi per ogni connessione; va bene per le mappe di
  prova, da misurare su mappe grandi. Ogni pennellata del master gli rimanda
  uno snapshot completo.
- **Visione di gruppo** disponibile nel server (`Config.GroupVision`) ma
  senza opzione da riga di comando.
- **Rimandato alla Fase 4:** luci e scurovisione (ora è tutto illuminato),
  immagini di sfondo per chunk, note e trappole del master, token "ultimo
  visto".
- **Strumenti del master ancora mancanti:** togliere token, cambiare
  velocità e visione dei PNG (creati con valori predefiniti), modificare o
  caricare mappe. I token dei giocatori scollegati restano sulla mappa e
  continuano a dare visione al loro giocatore.
- **Dalla Fase 1, ancora aperti:** nomi dei giocatori sui token, sicurezza
  (Fase 3), limiti di frequenza per connessione, persistenza, anteprima delle
  caselle raggiungibili, font della UI.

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

La procedura qui sotto è quella della Fase 1, con la sua mappa di prova
(ora sostituita da quella a stanze della Fase 2).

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
- **Versioni con la nebbia.** Risolto in Fase 2 con versioni per vista.
- **Strumenti del master.** Non si possono ancora aggiungere o togliere token,
  modificare la mappa o caricarne un'altra; i token dei giocatori scollegati
  restano sulla mappa.
- **Aiuti alla UI.** Nessuna anteprima delle caselle raggiungibili; testo con
  il font di debug di Ebitengine (`ebitenui` non ancora usato).
- **Persistenza.** Lo stato vive solo in memoria: chiudendo l'host la partita
  si perde.
