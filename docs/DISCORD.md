# Preparare il bot Discord

Il master lo fa una volta sola. Il bot gira dentro l'app del master: non c'è
nessun server da tenere acceso, ma serve un'applicazione Discord con il suo
bot, aggiunta al server dove si gioca.

Servono circa dieci minuti, un account Discord e il permesso di gestire il
server (o di chiedere a chi lo gestisce di aggiungere il bot).

## 1. Creare l'applicazione

1. Apri il [Developer Portal](https://discord.com/developers/applications)
   ed entra con il tuo account.
2. **New Application**: dai un nome (per esempio "GdR del giovedì"),
   accetta i termini e conferma. Il nome è quello che i giocatori vedranno
   sui messaggi del bot.
3. Facoltativo: in **General Information** puoi mettere un'icona e una
   descrizione.

## 2. Configurare il bot

1. Nel menu a sinistra apri **Bot**.
2. Disattiva **Public Bot**: così solo tu puoi aggiungerlo ai server.
3. Lascia **spenti** tutti i **Privileged Gateway Intents** (Presence,
   Server Members, Message Content): il bot non ne ha bisogno. Riceve i
   clic sui bottoni, non legge i messaggi della chat.
4. Premi **Reset Token**, conferma e **copia il token**. Discord lo mostra
   una volta sola; se lo perdi, ne generi uno nuovo con lo stesso bottone.

Il token è la password del bot: chi lo ha può farlo parlare a nome tuo. Non
incollarlo in chat, nei file o negli screenshot. L'app lo chiede una volta
e lo tiene nel portachiavi del sistema (Portachiavi su macOS, Gestione
credenziali su Windows, Secret Service su Linux).

## 3. Aggiungere il bot al server

1. Nel menu a sinistra apri **OAuth2**, poi **URL Generator**.
2. In **Scopes** spunta solo **bot**.
3. In **Bot Permissions** spunta:
   - **View Channels**, per vedere il canale della sessione;
   - **Send Messages**, per pubblicare "Sessione aperta" e le richieste di
     ingresso;
   - **Embed Links**, per i messaggi con riquadro;
   - **Manage Channels**, per creare a inizio partita il canale vocale e
     cancellarlo alla fine.
4. In fondo alla pagina compare un link: aprilo nel browser, scegli il
   server e premi **Autorizza**.

Il bot appare tra i membri del server, offline finché l'app del master non
è avviata.

**Permessi più stretti (facoltativo).** Manage Channels dato così vale per
tutto il server. Se preferisci limitarlo:

1. crea una categoria apposta (per esempio "GdR");
2. al passo 3 non spuntare Manage Channels;
3. nelle impostazioni della categoria, in **Permessi**, aggiungi il ruolo
   del bot e concedigli **Gestisci canali**.

Il canale di testo della sessione va messo dentro quella categoria: il bot
crea lì il canale vocale.

## 4. Copiare gli ID

L'app ha bisogno di tre numeri: il server, il canale di testo dove il bot
pubblica la sessione e il tuo utente (solo tu potrai approvare o rifiutare
i giocatori nuovi).

1. In Discord apri **Impostazioni utente**, poi **Avanzate**, e attiva
   **Modalità sviluppatore**.
2. Tasto destro (o pressione lunga sul telefono):
   - sull'icona del server: **Copia ID server**;
   - sul canale di testo scelto: **Copia ID canale**;
   - sul tuo nome: **Copia ID utente**.

Gli ID non sono segreti.

Scegli un canale che i giocatori vedono e dove il bot ha i permessi del
passo 3. Ai giocatori serve solo poter vedere il canale e premere i
bottoni: non devono poter scrivere.

## 5. Configurare l'app

Dal terminale, sulla macchina del master:

```sh
./gdr --discord-setup
```

L'app chiede il token senza mostrarlo mentre lo incolli, poi i tre ID, e
controlla con Discord che il bot veda il server e il canale. Il token va
nel portachiavi; il resto va in `discord.json` nella cartella di
configurazione dell'utente:

| Sistema | Cartella |
| --- | --- |
| macOS | `~/Library/Application Support/gdr` |
| Windows | `%AppData%\gdr` |
| Linux | `~/.config/gdr` |

Per cambiare token o canale basta rilanciare `--discord-setup`.

## Come funziona in partita

1. Il master avvia `./gdr --host :7777`. Il bot pubblica nel canale
   "Sessione aperta" con il bottone **Unisciti** e crea il canale vocale.
2. Un giocatore preme **Unisciti**.
   - **Se è già stato approvato**, riceve un messaggio visibile solo a
     lui con il link `gdr://…` da copiare e il link al canale vocale.
   - **Se è nuovo**, il bot scrive nel canale "X chiede di entrare" con i
     bottoni **Approva** e **Rifiuta**, che funzionano solo per il master.
     Dopo l'approvazione il giocatore preme di nuovo **Unisciti**.

   Chi è approvato resta nella lista anche nelle sessioni successive.
3. Il giocatore copia il link e lo apre. Discord rende cliccabili solo i
   link `http` e `https`, quindi un clic non basta:
   - **Windows:** Win+R, incolla il link e premi Invio (dopo aver lanciato
     una volta `gdr --register-scheme`);
   - **Linux:** `xdg-open "gdr://…"` (dopo `gdr --register-scheme`);
   - **macOS:** dal Terminale, `./gdr "gdr://…"`.

   Il link vale 10 minuti e una volta sola: per averne uno nuovo basta
   premere di nuovo **Unisciti**, dopo una decina di secondi. Chi ha il
   link entra al posto del giocatore, quindi non va condiviso.
4. Quando il master chiude l'app, il bot cancella il canale vocale e il
   bottone smette di funzionare.

## Se qualcosa non va

- **"token non valido"**: il token è stato rigenerato o copiato male.
  Rigeneralo (passo 2) e rilancia `--discord-setup`.
- **"Missing Access" o "Missing Permissions"**: il bot non vede il canale o
  non può creare canali. Controlla i permessi del passo 3 sul canale e
  sulla sua categoria.
- **All'avvio l'host scrive "bot Discord non configurato"**: manca
  `discord.json` o il token nel portachiavi; lancia `--discord-setup`.
- **Il bottone dà "Interazione non riuscita"**: l'app del master non è
  aperta, oppure il messaggio è di una sessione vecchia.
- **Revocare tutto**: nel Developer Portal premi **Reset Token**; il
  vecchio token smette subito di funzionare.
