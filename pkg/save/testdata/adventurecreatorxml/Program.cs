// Gera e lê sample.save, a amostra de pkg/save/adventurecreatorxml_test.go.
// Com esta pasta copiada para fora do repositório e montada em /src:
//
//   docker run --rm -v "$PWD:/src" -w /src mcr.microsoft.com/dotnet/sdk:8.0 dotnet run -- write sample.save
//   docker run --rm -v "$PWD:/src" -w /src mcr.microsoft.com/dotnet/sdk:8.0 dotnet run -- read sample.save
//
// As classes têm só alguns dos campos da referência pública do Adventure Creator, e os
// valores são inventados.
using System.Text;
using System.Text.Encodings.Web;
using System.Text.Json;
using System.Xml;
using System.Xml.Serialization;
using AC;

if (args[0] == "write")
{
    File.WriteAllText(args[1], "XML" + Xml.Write(Sample.Save()) + "||" + Xml.Write(Sample.Scenes()));
    return;
}
var text = File.ReadAllText(args[1])["XML".Length..];
var divider = text.IndexOf("||");
var show = new JsonSerializerOptions { IncludeFields = true, Encoder = JavaScriptEncoder.UnsafeRelaxedJsonEscaping };
Console.WriteLine(JsonSerializer.Serialize(Xml.Read<SaveData>(text[..divider]), show));
foreach (var scene in Xml.Read<List<SingleLevelData>>(text[(divider + 2)..]))
{
    Console.WriteLine(JsonSerializer.Serialize(scene, show));
    foreach (var s in scene.allScriptData)
        Console.WriteLine(JsonSerializer.Serialize<object>(s.data.Contains("<ConversationData") ? Xml.Read<ConversationData>(s.data) : Xml.Read<VisibilityData>(s.data), show));
}

static class Xml
{
    public static string Write<T>(T value)
    {
        using var stream = new MemoryStream();
        using (var writer = new XmlTextWriter(stream, new UTF8Encoding(false)))
            new XmlSerializer(typeof(T)).Serialize(writer, value);
        return Encoding.UTF8.GetString(stream.ToArray());
    }

    public static T Read<T>(string text) =>
        (T)new XmlSerializer(typeof(T)).Deserialize(new MemoryStream(Encoding.UTF8.GetBytes(text.TrimStart('\uFEFF'))))!;
}

static class Sample
{
    public static SaveData Save() => new()
    {
        mainData = new MainData { timeScale = 1, runtimeVariablesData = "4:12|9:250|11:Mira & <Téo>:-1", menuLockData = "2:True|8:False" },
        playerData = [new PlayerData { currentScene = 2, currentSceneName = "Porto", playerLocX = -1.5f, inventoryData = "3:2:#:#:#|7:4:#:#:#" }],
    };

    public static List<SingleLevelData> Scenes() =>
    [
        new()
        {
            allScriptData =
            [
                new ScriptData { objectID = 310, data = Xml.Write(new ConversationData { objectID = 310, lastOption = -1, _optionLabels = "Sim & não|Sair" }) },
                new ScriptData { objectID = 310, data = Xml.Write(new VisibilityData { objectID = 310, isOn = true }) },
            ],
            sceneNumber = 2, sceneName = "Porto", localVariablesData = "6:8",
        },
        new() { sceneNumber = 3, sceneName = "7" },
    ];
}

namespace AC
{
    public class SaveData
    {
        public MainData mainData = new();
        public List<PlayerData> playerData = [];
    }

    public class MainData
    {
        public int currentPlayerID;
        public float timeScale;
        public string previousSceneName = "";
        public string runtimeVariablesData = "";
        public string menuLockData = "";
        public bool cursorIsOff;
        public List<ScriptData> persistentScriptData = [];
    }

    public class PlayerData
    {
        public int playerID;
        public int currentScene;
        public string currentSceneName = "";
        public float playerLocX;
        public string inventoryData = "";
        public TeleportPlayerStartMethod tempTeleportPlayerStartMethod;
    }

    public enum TeleportPlayerStartMethod { SceneDefault, BasedOnPrevious, EnteredHere }

    public class SingleLevelData
    {
        public List<ScriptData> allScriptData = [];
        public int sceneNumber;
        public string sceneName = "";
        public string activeLists = "";
        public string localVariablesData = "";
    }

    public class ScriptData
    {
        public int objectID;
        public string data = "";
    }

    public class ConversationData
    {
        public int objectID;
        public bool savePrevented;
        public int lastOption;
        public string _optionLabels = "";
    }

    public class VisibilityData
    {
        public int objectID;
        public bool savePrevented;
        public bool isOn;
        public float fadeTime;
    }
}
