"""Gera o save inventado sandbox1, com a estrutura que o TLD-Save-Editor lê. O LZF é
escrito com a maior cópia possível, ao contrário do Go, que fica com a última."""
import base64
import json


def lzf(data):
    out, literal, seen, i = bytearray(), bytearray(), {}, 0

    def flush():
        for at in range(0, len(literal), 32):
            run = literal[at:at + 32]
            out.append(len(run) - 1)
            out.extend(run)
        literal.clear()

    while i < len(data):
        size, start = 0, 0
        for at in seen.get(data[i:i + 3], []):
            n = 0
            while i - at <= 8192 and n < 264 and i + n < len(data) and data[at + n] == data[i + n]:
                n += 1
            if n > size:
                size, start = n, at
        if size < 3:
            size = 1
            literal.append(data[i])
        else:
            flush()
            back = i - start - 1
            if size < 9:
                out.append((size - 2) << 5 | back >> 8)
            else:
                out.extend([7 << 5 | back >> 8, size - 9])
            out.append(back & 255)
        for at in range(i, i + size):
            seen.setdefault(data[at:at + 3], []).append(at)
        i += size
    flush()
    return bytes(out)


def text(value):
    return json.dumps(value, separators=(",", ":"))


def section(value):
    return base64.b64encode(lzf(text(value).encode())).decode()


def gear(name, units):
    return {"m_PrefabName": name, "m_SerializedGear": text({
        "m_HoursPlayed": 12.5, "m_Position": [1.0, 2.5, -3.0], "m_InstanceIDProxy": -41236,
        "m_CurrentHPProxy": 100.0, "m_WornOut": False,
        "m_StackableItemSerialized": text({"m_UnitsProxy": units}), "m_FoodItemSerialized": None})}


save = {
    "m_InternalName": "sandbox1", "m_DisplayName": "Sobrevivência", "m_Timestamp": "2026-12-24 10:00:00",
    "m_GameMode": "SANDBOX", "m_GameId": 3000000000, "m_Version": 77,
    "m_Dict": {
        "boot": section({"m_SceneName": "LakeRegion", "m_Version": 77}),
        "global": section({
            "m_Version": 77,
            "m_Condition_Serialized": text({"m_CurrentHPProxy": 63.5, "m_NeverDieProxy": False, "m_Last": float("nan")}),
            "m_Inventory_Serialized": text({"m_SerializedItems": [gear("GEAR_Rifle", 1), gear("GEAR_Matches", 12)],
                                            "m_QuickSelectInstanceIDs": [0, 0]}),
            "m_LogSerialized": text({"m_Note": "caf\u00e9 / a\u00e7\u00e3o", "m_Day": 3}),
            "m_StoryManagerSerialized": None,
        }),
        "info": section({"m_Title": "{sem fim"}),
        "LakeRegion": section({"m_Containers": [{"m_Guid": f"{i:08x}", "m_Serialized": text({"m_Inspected": i % 3 == 0})}
                                                for i in range(200)], "m_Snow": [0] * 2000}),
    },
}
with open("sandbox1", "wb") as f:
    f.write(lzf(json.dumps(save, separators=(",", ":"), ensure_ascii=False).encode()))
