// Gera e lê binary.save e options.prefs, as amostras de pkg/save/adventurecreator_test.go.
// Com esta pasta copiada para fora do repositório e montada em /src:
//
//   docker run --rm -v "$PWD:/src" -w /src mcr.microsoft.com/dotnet/sdk:8.0 dotnet run -- write .
//   docker run --rm -v "$PWD:/src" -w /src mcr.microsoft.com/dotnet/sdk:8.0 dotnet run -- read binary.save
//
// As classes têm só alguns dos campos da referência pública do Adventure Creator, e os
// valores são inventados. Só abra arquivos seus: o BinaryFormatter executa o que o
// arquivo mandar.
using System.Runtime.Serialization.Formatters.Binary;
using AC;

if (args[0] == "write")
{
    File.WriteAllText(Path.Combine(args[1], "binary.save"), "Binary" + Encode(Sample.Save()) + "||" + Encode(Sample.Scenes()));
    File.WriteAllText(Path.Combine(args[1], "options.prefs"), "Binary" + Encode(new OptionsData { sfxVolume = 1, linkedVariables = "32:1" }));
    return;
}
var text = File.ReadAllText(args[1])["Binary".Length..];
var divider = text.IndexOf("||");
var save = (SaveData)Decode(text[..divider]);
Console.WriteLine($"{save.mainData.timeScale} {save.mainData.runtimeVariablesData} {save.mainData.menuLockData}");
foreach (var p in save.playerData) Console.WriteLine($"{p.currentScene} {p.currentSceneName} {p.inventoryData}");
foreach (var s in (List<SingleLevelData>)Decode(text[(divider + 2)..])) Console.WriteLine($"{s.sceneNumber} {s.sceneName} {s.localVariablesData}");

static string Encode(object value)
{
    using var stream = new MemoryStream();
    new BinaryFormatter().Serialize(stream, value);
    return Convert.ToBase64String(stream.ToArray());
}

static object Decode(string text) => new BinaryFormatter().Deserialize(new MemoryStream(Convert.FromBase64String(text)));

static class Sample
{
    public static SaveData Save() => new()
    {
        mainData = new MainData { timeScale = 1, previousSceneName = "Cais", runtimeVariablesData = "0:1|1:250|2:Mira:-1|3:0.5", menuLockData = "3:True|8:False" },
        playerData = [new PlayerData { currentScene = 2, currentSceneName = "Farol", inventoryData = "40:1:#:#:#|12:3:#:#:#|40:2:#:#:#" }],
    };

    public static List<SingleLevelData> Scenes() =>
    [
        new() { sceneNumber = 2, sceneName = "Farol", localVariablesData = "0:7", activeLists = "" },
        new() { sceneNumber = 3, sceneName = "Cais", localVariablesData = "0:7", activeLists = "" },
    ];
}

namespace AC
{
    [Serializable]
    public class SaveData
    {
        public MainData mainData = new();
        public List<PlayerData> playerData = [];
    }

    [Serializable]
    public class MainData
    {
        public int currentPlayerID;
        public float timeScale;
        public string previousSceneName = "";
        public string runtimeVariablesData = "";
        public string menuLockData = "";
        public bool cursorIsOff;
    }

    [Serializable]
    public class PlayerData
    {
        public int playerID;
        public int currentScene;
        public string currentSceneName = "";
        public string inventoryData = "";
    }

    [Serializable]
    public class SingleLevelData
    {
        public int sceneNumber;
        public string sceneName = "";
        public string localVariablesData = "";
        public string activeLists = "";
    }

    [Serializable]
    public class OptionsData
    {
        public int language;
        public float sfxVolume;
        public string linkedVariables = "";
    }
}
