; Instalador de Windows (Inno Setup 6.7). Se instala solo para esta persona y no pide permisos de
; administrador. Lo llama instaladores/windows/construir.ps1, después de herramientas/construir.sh:
;   ISCC /DOrigen=C:\...\windows-amd64 /DSalida=C:\...\dist red.iss

#ifndef Origen
  #define Origen "..\..\dist\windows-amd64"
#endif
#ifndef Salida
  #define Salida "..\..\dist"
#endif
#include AddBackslash(Origen) + "datos.iss"

[Setup]
AppId={{6B0A4B0E-6E53-4C0F-9E0B-2E7B1C5D9A41}
AppName={#Nombre}
AppVersion={#Version}
AppVerName={#Nombre} {#Version}
AppPublisher=Red abierta de IA
VersionInfoVersion={#Version4}
DefaultDirName={autopf}\{#Nombre}
DisableProgramGroupPage=yes
DisableDirPage=auto
DisableReadyPage=no
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0.17763
; Claro u oscuro, como lo tenga puesto la persona. Las imágenes las dibuja herramientas/paquete: el asistente admite PNG
; desde la versión 6.5.2 y elige la que mejor le va a la pantalla.
WizardStyle=modern dynamic
WizardImageFile={#Origen}\asistente-lado-*.png
WizardSmallImageFile={#Origen}\asistente-alto-*.png
WizardImageFileDynamicDark={#Origen}\asistente-lado-*.png
WizardSmallImageFileDynamicDark={#Origen}\asistente-alto-*.png
Compression=lzma2/max
SolidCompression=yes
OutputDir={#Salida}
OutputBaseFilename=red-{#Version}-windows-x64
SetupIconFile={#Origen}\icono.ico
UninstallDisplayIcon={app}\{#Nombre}.exe
UninstallDisplayName={#Nombre}
CloseApplications=no
ShowLanguageDialog=auto

[Languages]
Name: "es"; MessagesFile: "compiler:Languages\Spanish.isl"
Name: "en"; MessagesFile: "compiler:Default.isl"

; Frases cortas y de tú, como las de la web, en los pasos que ve la persona.
[Messages]
es.WizardSelectDir=Dónde se instala
es.SelectDirDesc=Si no sabes qué poner, déjalo como está.
es.SelectDirLabel3=[name] se instala en esta carpeta.
es.SelectDirBrowseLabel=Pulsa Siguiente para seguir, o Examinar para elegir otra.
es.DiskSpaceGBLabel=Hacen falta entre 4 y 24 GB libres, según la IA que pueda usar tu ordenador.
es.DiskSpaceMBLabel=Hacen falta entre 4 y 24 GB libres, según la IA que pueda usar tu ordenador.
es.WizardSelectTasks=Dos detalles
es.SelectTasksDesc=Puedes cambiarlos después.
es.SelectTasksLabel2=Marca lo que quieras y pulsa Siguiente.
es.WizardReady=Todo listo
es.ReadyLabel1=[name] se instala solo para ti. No pide permisos de administrador.
es.ReadyLabel2a=Pulsa Instalar, o Atrás si quieres cambiar algo.
es.ReadyLabel2b=Pulsa Instalar.
es.WizardPreparing=Un momento
es.PreparingDesc=Se prepara la instalación de [name].
es.CannotContinue=Así no se puede seguir. Pulsa Cancelar para salir.
es.InstallingLabel=Espera un momento.
es.ExitSetupMessage=Todavía no está instalado. ¿Quieres salir?
es.FinishedHeadingLabel=[name] ya está instalado
es.FinishedLabel=Se abre en tu navegador y deja un icono junto al reloj.%n%nLa primera vez hay que bajar la IA. El programa te dice cuánto ocupa.
es.FinishedLabelNoIcons=Se abre en tu navegador y deja un icono junto al reloj.%n%nLa primera vez hay que bajar la IA. El programa te dice cuánto ocupa.
es.ClickFinish=Pulsa Finalizar para salir.
es.ConfirmUninstall=¿Quieres quitar %1 de este ordenador?
es.UninstalledAll=%1 se ha quitado de este ordenador.
en.WizardSelectDir=Where to install it
en.SelectDirDesc=If you are not sure, leave it as it is.
en.SelectDirLabel3=[name] will be installed in this folder.
en.SelectDirBrowseLabel=Click Next to go on, or Browse to choose another one.
en.DiskSpaceGBLabel=It needs between 4 and 24 GB of free space, depending on the AI your computer can use.
en.DiskSpaceMBLabel=It needs between 4 and 24 GB of free space, depending on the AI your computer can use.
en.WizardSelectTasks=Two details
en.SelectTasksDesc=You can change them later.
en.SelectTasksLabel2=Tick what you want and click Next.
en.WizardReady=All set
en.ReadyLabel1=[name] is installed just for you. It does not ask for administrator rights.
en.ReadyLabel2a=Click Install, or Back if you want to change something.
en.ReadyLabel2b=Click Install.
en.WizardPreparing=One moment
en.PreparingDesc=Getting ready to install [name].
en.CannotContinue=It cannot go on like this. Click Cancel to exit.
en.InstallingLabel=Wait a moment.
en.ExitSetupMessage=It is not installed yet. Do you want to exit?
en.FinishedHeadingLabel=[name] is installed
en.FinishedLabel=It opens in your browser and leaves an icon next to the clock.%n%nThe first time, it has to download the AI. The program tells you how much space it takes.
en.FinishedLabelNoIcons=It opens in your browser and leaves an icon next to the clock.%n%nThe first time, it has to download the AI. The program tells you how much space it takes.
en.ClickFinish=Click Finish to exit.
en.ConfirmUninstall=Do you want to remove %1 from this computer?
en.UninstalledAll=%1 has been removed from this computer.

[CustomMessages]
es.Escritorio=Poner un icono en el escritorio
en.Escritorio=Put an icon on the desktop
es.Arranque=Abrirlo al encender el ordenador
en.Arranque=Open it when the computer starts
es.Abrir=Abrir {#Nombre} ahora
en.Abrir=Open {#Nombre} now
es.NoCierra=El programa sigue abierto. Ciérralo desde su icono, junto al reloj, y vuelve a probar.
en.NoCierra=The program is still open. Close it from its icon, next to the clock, and try again.
es.Palabras=Si tienes monedas, dependen de tus 12 palabras. Apúntalas en papel antes de seguir: están en el programa, en la página de tu cartera. Nadie puede recuperarlas, tampoco nosotros.%n%n¿Quieres borrar el programa ahora?
en.Palabras=If you have coins, they depend on your 12 words. Write them down on paper before you go on: they are in the program, on your wallet page. Nobody can recover them, not even us.%n%nDo you want to remove the program now?
es.Datos=El programa ya está borrado.%n%n¿Borrar también tus datos? Son la IA bajada, los ajustes y tu cartera con sus 12 palabras.%n%nSi no estás seguro, elige «No»: se quedan guardados por si vuelves a instalarlo.
en.Datos=The program has been removed.%n%nDelete your data too? That is the downloaded AI, the settings and your wallet with its 12 words.%n%nIf you are not sure, choose "No": they stay saved in case you install it again.

[Tasks]
Name: "escritorio"; Description: "{cm:Escritorio}"; Flags: unchecked
Name: "arranque"; Description: "{cm:Arranque}"; Flags: unchecked

[InstallDelete]
; Las piezas del motor cambian de una versión a otra: no deben quedar restos de la anterior.
Type: filesandordirs; Name: "{app}\motor"

[Files]
Source: "{#Origen}\programa\*"; DestDir: "{app}"; Excludes: "paquete.txt"; Flags: ignoreversion recursesubdirs createallsubdirs
Source: "{#Origen}\instalador.txt"; DestDir: "{app}"; DestName: "paquete.txt"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\{#Nombre}"; Filename: "{app}\{#Nombre}.exe"; Parameters: "app"
Name: "{autodesktop}\{#Nombre}"; Filename: "{app}\{#Nombre}.exe"; Parameters: "app"; Tasks: escritorio

[Registry]
; El mismo valor que escribe el ajuste «Empezar al encender el ordenador» del programa.
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: string; ValueName: "org.rv1.red"; ValueData: """{app}\{#Nombre}.exe"" app --oculto"; Tasks: arranque

[Run]
Filename: "{app}\{#Nombre}.exe"; Parameters: "app"; Description: "{cm:Abrir}"; Flags: nowait postinstall skipifsilent
Filename: "{app}\{#Nombre}.exe"; Parameters: "app --esperar"; Flags: nowait; Check: Actualizando

[Code]
{ El propio programa llama al instalador con /ACTUALIZAR=1 cuando la persona pulsa «Actualizar». }
function Actualizando: Boolean;
begin
  Result := ExpandConstant('{param:ACTUALIZAR|0}') = '1';
end;

{ Pide al programa abierto que se cierre y espera. No hay ninguno abierto: también vale. }
function CerrarPrograma(Carpeta: String): Boolean;
var
  Codigo: Integer;
begin
  Result := True;
  if FileExists(Carpeta + '\red.exe') then
    if Exec(Carpeta + '\red.exe', 'cerrar', Carpeta, SW_HIDE, ewWaitUntilTerminated, Codigo) then
      Result := Codigo = 0;
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  Result := '';
  if not CerrarPrograma(ExpandConstant('{app}')) then
    Result := CustomMessage('NoCierra');
end;

function Datos: String;
begin
  Result := ExpandConstant('{localappdata}\Red');
end;

function InitializeUninstall: Boolean;
begin
  Result := True;
  if (not UninstallSilent) and FileExists(Datos + '\datos\cartera.json') then
    Result := MsgBox(CustomMessage('Palabras'), mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES;
  if Result and not CerrarPrograma(ExpandConstant('{app}')) then
  begin
    if not UninstallSilent then
      MsgBox(CustomMessage('NoCierra'), mbError, MB_OK);
    Result := False;
  end;
end;

procedure CurUninstallStepChanged(Paso: TUninstallStep);
begin
  if Paso = usPostUninstall then
  begin
    RegDeleteValue(HKEY_CURRENT_USER, 'Software\Microsoft\Windows\CurrentVersion\Run', 'org.rv1.red');
    { En silencio nunca se borran los datos: no hay nadie a quien preguntar. }
    if (not UninstallSilent) and DirExists(Datos) then
      if MsgBox(CustomMessage('Datos'), mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES then
        DelTree(Datos, True, True, True);
  end;
end;
