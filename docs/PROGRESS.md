# Avanzamento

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
