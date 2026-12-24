<div align="center">

<!-- Badges de Status do GitHub -->
![GitHub Stars](https://www.shieldcn.dev/github/stars/bgluis/save-maker.svg?variant=secondary&size=sm)
![GitHub Forks](https://www.shieldcn.dev/github/forks/bgluis/save-maker.svg?variant=secondary&size=sm)
![Watchers](https://www.shieldcn.dev/github/watchers/bgluis/save-maker.svg?variant=secondary&size=sm)
![Contributors](https://www.shieldcn.dev/github/contributors/bgluis/save-maker.svg?theme=emerald&size=sm)
![License](https://www.shieldcn.dev/github/license/bgluis/save-maker.svg?variant=ghost&size=sm)

<br/>

<!-- Badges das Tecnologias Utilizadas -->
![Go](https://shieldcn.dev/badge/Go-1.27+-00ADD8.svg?logo=go&variant=branded&size=sm)
![Linux](https://shieldcn.dev/badge/Linux-FCC624.svg?logo=linux&variant=branded&size=sm)
![Windows](https://shieldcn.dev/badge/Windows-10%2F11-0078D4.svg?logo=windows&variant=branded&size=sm)

  <h3>Save Maker</h3>
  Ferramentas para RPG Maker: edite saves, desempacote jogos e decifre imagens e áudios.

  <br/>

  <p align="center">
    <b>Português</b> &nbsp;•&nbsp; <a href="README.en.md">English</a>
  </p>
</div>

# 📖 Sobre
O **Save Maker** é um conjunto de ferramentas para jogos de **RPG Maker** e **Wolf RPG**, em um único binário sem dependências: edita saves, extrai os pacotes em que os jogos são distribuídos e decifra imagens e áudios. Funciona em janela, no terminal e por linha de comando.

Ele prepara o jogo; para traduzi-lo, use o [Slime RPG](https://github.com/BGLuis/slime-rpg).

### 🧰 Ferramentas

| Ferramenta | O que faz |
|---|---|
| **Editor de saves** | Ouro, itens, personagens, switches e variáveis, com os nomes do banco de dados do jogo; desfazer e refazer; `.bak` automático antes de gravar. |
| **`info`** | Identifica o motor, o empacotamento e a criptografia, e sugere o próximo passo. |
| **`unpack`** | Extrai `.rgssad` (XP), `.rgss2a` (VX), `.rgss3a` (VX Ace), `.wolf` (Wolf RPG) e jogos em um único `.exe` do **Enigma Virtual Box**, restaurando também o executável original. |
| **`decrypt` / `encrypt`** | Decifra e cifra imagens e áudios do MV (`.rpgmvp`, `.rpgmvm`, `.rpgmvo`) e do MZ (`.png_`, `.m4a_`, `.ogg_`). A chave vem do `System.json` ou é deduzida de uma imagem. |
| **`export` / `import`** | Converte saves em JSON legível e, no MV/MZ e no Easy Save 3, de volta. |

### 🎮 Saves suportados

| Motor | Extensões | Situação |
|---|---|---|
| **RPG Maker MV** | `.rpgsave` | ✅ Testado com save real. |
| **RPG Maker MZ** | `.rmmzsave` | ✅ Testado com dados reais recomprimidos no formato do MZ. |
| **RPG Maker VX Ace / VX / XP** | `.rvdata2`, `.rvdata`, `.rxdata` | ⚠️ Testado com saves sintéticos. |
| **RPG Maker 2000 / 2003** | `.lsd` | ⚠️ Testado com um save gerado pelo [liblcf](https://github.com/EasyRPG/liblcf). |
| **JSON genérico** | `.json`, `.sav`, `.dat`, `.txt` | ✅ JSON puro, gzip, zlib, LZString ou base64, em até 4 camadas. |
| **Wolf RPG Editor** | `.sav` | ⚠️ Experimental. Os campos são localizados pelos nomes que o autor do jogo deu às tabelas. Se o pareamento de nomes errar, crie `wolf_name_map.json` na pasta do save (ex.: `{"7": 2, "8": 3, "9": 4}`, tipo do save → tipo do DataBase). |
| **Unity (Easy Save 3)** | `.es3` ou outra | ⚠️ Experimental, testado só com saves sintéticos. Puro ou em gzip; edita os valores pela árvore de dados e o ouro quando ele está na raiz. |
| **Unity (Easy Save 3) com senha** | `.es3` | ⚠️ Experimental, testado só com saves sintéticos, cifrados pelo OpenSSL; nenhum save editado foi aberto em um jogo. Você informa a senha: o Save Maker não a descobre nem a grava. A janela e o terminal a pedem ao abrir; o `export`, no terminal ou pela variável de ambiente `SAVE_MAKER_PASSWORD`. O JSON exportado sai sem cifra e não volta a ser save. |
| **Unity (Adventure Creator)** | `.save`, `.json` ou outra | ⚠️ Experimental. Edição pela árvore de dados, com as variáveis e o inventário também item por item. Abre os saves em binário, em JSON e em XML, o padrão no iPhone. O XML não diz o tipo de cada campo: em um que o Save Maker não conhece, um número inteiro só aceita outro inteiro. Editado só em saves sintéticos, os binários e os em XML gerados e relidos por um programa .NET 8 sem a Unity; o texto de um save real em XML, publicado por um desenvolvedor, abre e sai idêntico. Nenhum foi aberto em um jogo. |
| **Unity / .NET (BinaryFormatter)** | `.dat`, `.save`, `.sav`, `.bin` ou sem extensão | ⚠️ Experimental. Edição pela árvore de dados. Testado só com saves sintéticos, gerados por um programa .NET 8. |
| **Unity (Pixel Crushers)** | `.dat`, `.json` ou outra | ⚠️ Experimental. Saves em JSON do Save System da Pixel Crushers, usado por Dialogue System, Quest Machine e Love/Hate. A árvore de dados mostra cada componente pela chave e abre os dados dele quando são JSON; Lua e outros textos são editados inteiros. Testado com um save real de um jogo e com um save de teste de outro projeto; nenhum save editado foi aberto em um jogo. O binário abre como Unity / .NET, sem abrir os dados dos componentes, e só foi testado com um save sintético. Saves com senha não abrem. |
| **Godot 4** | `.cfg`, `.save`, `.sav`, `.dat` | ⚠️ Experimental. Testado só com saves sintéticos, gerados e relidos pelo Godot 4.8. Abre `ConfigFile` e arquivos de `store_var`; objetos aparecem só para leitura e arquivos criptografados não abrem. |
| **GameMaker** | `.ini`, `.json`, `.sav` ou outra | ⚠️ Experimental. Testado só com saves sintéticos, feitos a partir do manual e do código do runtime HTML5, sem rodar o GameMaker. Abre os INI de `ini_open` pela árvore de dados e o JSON de `json_stringify` como JSON genérico. O texto de `ds_map_write` aparece sem ser interpretado, e `ds_map_secure_save` não abre. |
| **Unreal Engine 4 / 5** | `.sav` | ⚠️ Experimental. Edição pela árvore de dados. Testado só com saves sintéticos da 4.27 e da 5.4, gerados e relidos pelo [uesave](https://github.com/trumank/uesave), e, na leitura, com os dois saves de exemplo do uesave; nenhum foi aberto em um jogo. O que o leitor não conhece aparece só para leitura. Não abre saves com compressão ou cabeçalho próprio do jogo, exceto os do Palworld. |
| **Palworld** | `.sav` | ⚠️ Experimental. Abre os saves em zlib (`PlZ`) e em Oodle (`PlM`), de até 512 MB descomprimidos, e edita pela árvore de dados. Sem edição, o arquivo sai idêntico; editado, é gravado sempre em `PlZ`. **Não foi verificado se o jogo aceita um save editado.** Testado na leitura e na regravação com 51 saves públicos. No `Level.sav`, nome, nível, Pals e inventário ficam em campos `RawData`, que aparecem como bytes, sem decodificação. Um `Level.sav` de 260 MB descomprimidos pode ocupar mais de 4 GB de memória durante a edição. |
| **Pixel Game Maker MV** | `.json` | ⚠️ Experimental. Edita os switches e as variáveis do projeto, com os nomes do `Resources/data/project.json`, e o resto pela árvore de dados. Testado com um save real gravado no editor; nenhum save editado foi aberto em um jogo. Não abre saves cifrados nem os que guardam `NaN` ou `Infinity`. Ao salvar de novo, o jogo pode apagar o `.bak` criado aqui, porque usa o mesmo nome. |
| **Smile Game Builder** | `.sgs` | ⚠️ Experimental. Edita o dinheiro, o HP e o MP dos personagens, os switches e as variáveis, sem os nomes, que não estão no save. O formato foi medido em um único save, da versão web de um jogo; valores mudados à mão nele apareceram no jogo, mas nenhum save gravado pelo Save Maker nem da versão para Windows foi testado. O dinheiro só aparece quando os dois campos antes dele são zero, como no save medido, que tinha um só personagem e nenhum item. O nível só pode ser visto. Não abre os saves do RPG Developer Bakin, que usam a mesma extensão. |
| **Visionaire Studio 4 / 5** | `.dat` | ⚠️ Experimental. Edita, pela árvore de dados, as condições e os valores inteiros; os textos e os decimais aparecem só para leitura. Conferido com nove saves reais publicados pela Daedalic, de Deponia 3.2 a Pillars of the Earth; nenhum save editado foi aberto em um jogo. O suporte ao Visionaire 5 se apoia em um só desses saves, o de Pillars of the Earth. Nele, cada valor também guarda um decimal, que é -1 ou igual ao inteiro; a edição não atualiza o decimal e, onde ele não é -1, pode não ter efeito no jogo. Não abre saves com o conteúdo cifrado, como os de Deponia 2.0 e Memoria. |
| **The Long Dark** (Unity) | sem extensão (`sandbox1`) | ⚠️ Experimental. JSON em LZF, editado pela árvore de dados, que abre também as seções de `m_Dict` e os textos em JSON dentro delas. Testado só com saves sintéticos, feitos a partir do código de editores e mods do jogo; nenhum save real foi aberto, nem um editado foi carregado no jogo. O `export` serve só para consulta. |
| **INI genérico** | `.ini`, `.cfg` ou outra | ⚠️ Experimental. Só com números, `true`/`false` e textos entre aspas, todos dentro de uma seção. |

Saves de qualquer um desses motores também abrem quando estão dentro de gzip, zlib ou base64 (ex.: um `.rvdata2` em gzip) e são gravados de volta do mesmo jeito.

⚠️ Zstd, LZ4 (quadro), Brotli, BZip2, XZ, LZMA e Base64URL também são aceitos por fora de um save, mas são experimentais: foram testados só com saves sintéticos, comprimidos pelas ferramentas originais.

⚠️ Experimental: também abrem de dentro de um ZIP ou TAR (inclusive `.tar.gz`), testado só com pacotes sintéticos. O pacote precisa ter um único save e no máximo 1000 arquivos, sem senha no save. Ao gravar, os outros arquivos mantêm conteúdo, ordem, nomes, datas e permissões; no ZIP, perdem-se só metadados secundários, como a data de acesso.

# 📋 Motivo
Apenas uma ferramenta para editar saves quando jogos bugam, que cresceu para as outras tarefas de quem mexe com RPG Maker.

# 💻 Como iniciar

### Requisitos
- [Go 1.27+](https://go.dev/dl/)
- [Task](https://taskfile.dev/) *(opcional)*
- Para a janela no Linux, GTK 3 (`libgtk-3-0t64` no Debian 13 e no Ubuntu 24.04, `libgtk-3-0` nos anteriores). Nomes em japonês precisam de uma fonte japonesa instalada.

### Instalação
```sh
git clone https://github.com/bgluis/save-maker.git
cd save-maker
go build -o bin/save-maker ./cmd/save-maker

# Ou, com o Task:
task build            # compila em bin/
task install-cli      # instala em ~/.local/bin com os atalhos (rse, sm…)
task install-desktop  # também cria o menu de botão direito (Linux)
```

### Como usar
```sh
save-maker                          # terminal (ou janela, fora de um terminal)
save-maker --gui save/file1.rpgsave # abre um save na janela
save-maker --tui "/jogos/Meu Jogo"  # mostra as ferramentas para um jogo

save-maker info "/jogos/Meu Jogo"
save-maker unpack "/jogos/Meu Jogo/Game.rgss3a" -o extraido
save-maker unpack "/jogos/Meu Jogo/Game.exe"     # Enigma Virtual Box, em Game_extraido
save-maker decrypt "/jogos/Meu Jogo"             # grava em "Meu Jogo_decifrado"
save-maker decrypt "/jogos/Meu Jogo" --in-place  # grava no jogo e ajusta System.json
save-maker export save/file1.rpgsave save1.json
save-maker import save1.json save/file1_editado.rpgsave
```

Nenhum comando apaga os arquivos originais do jogo.

### Janela
Abre com o nome Mimic RPG e reúne a biblioteca de jogos, a prévia dos saves, todas as telas do editor, as ferramentas do jogo e temas claros e escuros. `Ctrl K` busca telas, heróis, itens, switches e variáveis; `Ctrl O` abre um arquivo.

⚠️ Testada à mão só no Linux, com saves do MV. No Windows, só os testes automáticos rodaram.

### Testes
```sh
go test ./...
```

# 🐍 Versão em Python
A versão original, só com o editor de saves, está na branch [`legacy/python`](https://github.com/BGLuis/save-maker/tree/legacy/python) e não recebe mais mudanças.

# 🙏 Créditos
O desempacotador do Enigma Virtual Box (`pkg/enigma`) é um porte em Go do [evbunpack](https://github.com/mos9527/evbunpack), sob a licença [Apache 2.0](pkg/enigma/LICENSE).

O leitor de saves da Unreal Engine (`pkg/gvas`) foi escrito com o [uesave](https://github.com/trumank/uesave), de Truman Kilen (licença MIT), como referência do formato GVAS.

O descompressor dos saves `PlM` do Palworld (`pkg/oodle`) é um porte em Go do [kraken-decode](https://github.com/MaddisonM79/kraken-decode), de MaddisonM79, sob a licença [MIT](pkg/oodle/LICENSE). As amostras em `pkg/oodle/testdata` também vêm de lá.

# 🤝 Contribuidores
 <a href="https://github.com/bgluis/save-maker/graphs/contributors">
   <img src="https://contrib.rocks/image?repo=bgluis/save-maker"/>
 </a>
