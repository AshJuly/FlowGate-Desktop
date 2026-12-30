using System;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.IO.Compression;
using System.Reflection;
using System.Runtime.InteropServices;
using System.Text.RegularExpressions;
using System.Windows.Forms;
using Microsoft.Win32;

[assembly: AssemblyTitle("FlowGate 安装向导")]
[assembly: AssemblyDescription("FlowGate Windows 应用分流客户端安装与卸载程序")]
[assembly: AssemblyCompany("AshJuly")]
[assembly: AssemblyProduct("FlowGate")]
[assembly: AssemblyVersion("__FLOWGATE_ASM_VER__")]

namespace FlowGateInstaller
{
    static class Program
    {
        public const string AppVersion = "__FLOWGATE_VER__";

        [DllImport("user32.dll")]
        private static extern bool SetProcessDPIAware();

        [DllImport("wininet.dll", SetLastError = true)]
        private static extern bool InternetSetOption(IntPtr hInternet, int dwOption, IntPtr lpBuffer, int lpdwBufferLength);

        [STAThread]
        static void Main(string[] args)
        {
            try { SetProcessDPIAware(); } catch { }
            Application.EnableVisualStyles();
            Application.SetCompatibleTextRenderingDefault(false);

            foreach (string a in args)
            {
                if (string.Equals(a, "--uninstall", StringComparison.OrdinalIgnoreCase))
                {
                    RunUninstall();
                    return;
                }
            }

            Application.Run(new SetupForm());
        }

        public static bool IsWindowsDarkMode()
        {
            try
            {
                using (RegistryKey k = Registry.CurrentUser.OpenSubKey(@"Software\Microsoft\Windows\CurrentVersion\Themes\Personalize", false))
                {
                    if (k != null)
                    {
                        object v = k.GetValue("AppsUseLightTheme");
                        if (v != null && Convert.ToInt32(v) == 0) return true;
                    }
                }
            }
            catch { }
            return false;
        }

        public static string GetAppDataFlowGateDir()
        {
            return Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ApplicationData), "FlowGate");
        }

        // Only stop FlowGate.exe and mihomo binaries located inside FlowGate's own directories (never touch FlClash or other clients).
        public static void StopOwnedProcesses(string installDir)
        {
            string normInstall = string.IsNullOrEmpty(installDir) ? "" : Path.GetFullPath(installDir).TrimEnd('\\') + "\\";
            string appDataBin = Path.GetFullPath(Path.Combine(GetAppDataFlowGateDir(), "bin")).TrimEnd('\\') + "\\";

            foreach (Process p in Process.GetProcesses())
            {
                try
                {
                    if (p.Id == Process.GetCurrentProcess().Id) continue;
                    string pName = p.ProcessName;
                    if (!pName.StartsWith("FlowGate", StringComparison.OrdinalIgnoreCase) &&
                        !pName.StartsWith("mihomo", StringComparison.OrdinalIgnoreCase))
                    {
                        continue;
                    }

                    string fullPath = "";
                    try { fullPath = Path.GetFullPath(p.MainModule.FileName); } catch { continue; }

                    bool owned = false;
                    if (!string.IsNullOrEmpty(normInstall) && fullPath.StartsWith(normInstall, StringComparison.OrdinalIgnoreCase))
                    {
                        owned = true;
                    }
                    if (fullPath.StartsWith(appDataBin, StringComparison.OrdinalIgnoreCase))
                    {
                        owned = true;
                    }
                    if (owned)
                    {
                        try { p.Kill(); p.WaitForExit(2500); } catch { }
                    }
                }
                catch { }
                finally { try { p.Dispose(); } catch { } }
            }
        }

        private static string ExtractJsonString(string json, string key)
        {
            Match m = Regex.Match(json, "\"" + Regex.Escape(key) + "\"\\s*:\\s*\"((?:\\\\.|[^\"])*)\"");
            if (!m.Success) return "";
            return Regex.Unescape(m.Groups[1].Value);
        }

        private static bool ExtractJsonBool(string json, string key)
        {
            Match m = Regex.Match(json, "\"" + Regex.Escape(key) + "\"\\s*:\\s*(true|false)");
            return m.Success && m.Groups[1].Value == "true";
        }

        private static int ExtractJsonInt(string json, string key)
        {
            Match m = Regex.Match(json, "\"" + Regex.Escape(key) + "\"\\s*:\\s*(\\d+)");
            int val;
            if (m.Success && int.TryParse(m.Groups[1].Value, out val)) return val;
            return 0;
        }

        private static string ExtractJsonObject(string json, string key)
        {
            int idx = json.IndexOf("\"" + key + "\"", StringComparison.Ordinal);
            if (idx < 0) return "";
            int open = json.IndexOf('{', idx);
            if (open < 0) return "";
            int depth = 0;
            for (int i = open; i < json.Length; i++)
            {
                if (json[i] == '{') depth++;
                else if (json[i] == '}')
                {
                    depth--;
                    if (depth == 0) return json.Substring(open, i - open + 1);
                }
            }
            return "";
        }

        // Restore system proxy & user env from sysproxy-snapshot.json if FlowGate still owns them.
        public static bool RestoreProxyAndEnvFromSnapshot()
        {
            bool restoredProxy = false;
            try
            {
                using (RegistryKey rk = Registry.CurrentUser.OpenSubKey(@"Software\Microsoft\Windows\CurrentVersion\Run", true))
                {
                    if (rk != null) rk.DeleteValue("FlowGateDesktop", false);
                }

                string snapPath = Path.Combine(GetAppDataFlowGateDir(), "runtime", "sysproxy-snapshot.json");
                if (!File.Exists(snapPath)) return false;

                string raw = File.ReadAllText(snapPath);
                bool ownedProxy = ExtractJsonBool(raw, "ownedProxy");
                string appliedServer = ExtractJsonString(raw, "appliedServer");

                if (ownedProxy && !string.IsNullOrEmpty(appliedServer))
                {
                    using (RegistryKey k = Registry.CurrentUser.OpenSubKey(@"Software\Microsoft\Windows\CurrentVersion\Internet Settings", true))
                    {
                        if (k != null)
                        {
                            string curSrv = Convert.ToString(k.GetValue("ProxyServer", ""));
                            if (curSrv.IndexOf(appliedServer, StringComparison.OrdinalIgnoreCase) >= 0)
                            {
                                string prevObj = ExtractJsonObject(raw, "prevProxy");
                                int prevEn = ExtractJsonInt(prevObj, "proxyEnable");
                                string prevSrv = ExtractJsonString(prevObj, "proxyServer");
                                string prevOvr = ExtractJsonString(prevObj, "proxyOverride");
                                string prevPac = ExtractJsonString(prevObj, "autoConfigUrl");

                                k.SetValue("ProxyEnable", prevEn, RegistryValueKind.DWord);
                                if (!string.IsNullOrEmpty(prevSrv)) k.SetValue("ProxyServer", prevSrv, RegistryValueKind.String);
                                else k.DeleteValue("ProxyServer", false);

                                if (!string.IsNullOrEmpty(prevOvr)) k.SetValue("ProxyOverride", prevOvr, RegistryValueKind.String);
                                else k.DeleteValue("ProxyOverride", false);

                                if (!string.IsNullOrEmpty(prevPac)) k.SetValue("AutoConfigURL", prevPac, RegistryValueKind.String);
                                else k.DeleteValue("AutoConfigURL", false);

                                InternetSetOption(IntPtr.Zero, 39, IntPtr.Zero, 0);
                                InternetSetOption(IntPtr.Zero, 37, IntPtr.Zero, 0);
                                restoredProxy = true;
                            }
                        }
                    }
                }

                bool ownedEnv = ExtractJsonBool(raw, "ownedEnv");
                string appliedEnv = ExtractJsonString(raw, "appliedEnvUrl");
                string appliedNoProxy = ExtractJsonString(raw, "appliedNoProxy");
                if (ownedEnv && (!string.IsNullOrEmpty(appliedEnv) || !string.IsNullOrEmpty(appliedNoProxy)))
                {
                    string prevEnvObj = ExtractJsonObject(raw, "prevEnv");
                    using (RegistryKey ek = Registry.CurrentUser.OpenSubKey(@"Environment", true))
                    {
                        if (ek != null)
                        {
                            if (!string.IsNullOrEmpty(appliedEnv))
                            {
                                RestoreSingleEnv(ek, "HTTP_PROXY", appliedEnv, ExtractJsonObject(prevEnvObj, "httpProxy"));
                                RestoreSingleEnv(ek, "HTTPS_PROXY", appliedEnv, ExtractJsonObject(prevEnvObj, "httpsProxy"));
                            }
                            if (!string.IsNullOrEmpty(appliedNoProxy))
                            {
                                RestoreSingleEnv(ek, "NO_PROXY", appliedNoProxy, ExtractJsonObject(prevEnvObj, "noProxy"));
                            }
                        }
                    }
                }

                try { File.Delete(snapPath); } catch { }
            }
            catch { }
            return restoredProxy;
        }

        private static void RestoreSingleEnv(RegistryKey ek, string varName, string appliedVal, string prevObj)
        {
            string cur = Convert.ToString(ek.GetValue(varName, ""));
            if (!string.Equals(cur.Trim(), appliedVal, StringComparison.OrdinalIgnoreCase)) return;
            bool existed = ExtractJsonBool(prevObj, "existed");
            string val = ExtractJsonString(prevObj, "value");
            if (existed) ek.SetValue(varName, val, RegistryValueKind.String);
            else ek.DeleteValue(varName, false);
        }

        // Restore HKCU Chrome QuicAllowed policy ONLY when FlowGate owns chrome-quic-snapshot.json
        // AND the current HKCU value is still the 0 written by FlowGate.
        public static bool RestoreChromeQuicFromSnapshot()
        {
            try
            {
                string snapPath = Path.Combine(GetAppDataFlowGateDir(), "runtime", "chrome-quic-snapshot.json");
                if (!File.Exists(snapPath)) return false;

                string raw = File.ReadAllText(snapPath);
                bool owned = ExtractJsonBool(raw, "owned");
                if (!owned)
                {
                    try { File.Delete(snapPath); } catch { }
                    return false;
                }

                int appliedVal = ExtractJsonInt(raw, "appliedVal");
                bool prevExisted = ExtractJsonBool(raw, "prevExisted");
                int prevVal = ExtractJsonInt(raw, "prevVal");

                bool restored = false;
                const string policySubKey = @"SOFTWARE\Policies\Google\Chrome";
                using (RegistryKey k = Registry.CurrentUser.OpenSubKey(policySubKey, true))
                {
                    if (k != null)
                    {
                        object curObj = k.GetValue("QuicAllowed", null);
                        if (curObj != null)
                        {
                            int curVal = Convert.ToInt32(curObj);
                            if (curVal == appliedVal)
                            {
                                if (prevExisted)
                                {
                                    k.SetValue("QuicAllowed", prevVal, RegistryValueKind.DWord);
                                }
                                else
                                {
                                    k.DeleteValue("QuicAllowed", false);
                                    if (k.ValueCount == 0 && k.SubKeyCount == 0)
                                    {
                                        k.Close();
                                        try { Registry.CurrentUser.DeleteSubKey(policySubKey, false); } catch { }
                                    }
                                }
                                restored = true;
                            }
                        }
                    }
                }

                try { File.Delete(snapPath); } catch { }
                return restored;
            }
            catch { }
            return false;
        }

        private static void RunUninstall()
        {
            DialogResult dr = MessageBox.Show(
                "确定要卸载 FlowGate v" + AppVersion + " 吗？",
                "卸载 FlowGate",
                MessageBoxButtons.YesNo,
                MessageBoxIcon.Question
            );
            if (dr != DialogResult.Yes) return;

            DialogResult delData = MessageBox.Show(
                "是否同时删除已保存的订阅链接与分流规则配置（位于 %APPDATA%\\FlowGate）？\n\n选择「是」：彻底删除所有配置、订阅与缓存\n选择「否」：仅删除程序与内核缓存，保留订阅和规则文件",
                "配置数据清理选项",
                MessageBoxButtons.YesNo,
                MessageBoxIcon.Question
            );

            string exePath = Assembly.GetExecutingAssembly().Location;
            string installDir = Path.GetDirectoryName(exePath);

            StopOwnedProcesses(installDir);
            bool proxyRestored = RestoreProxyAndEnvFromSnapshot();
            bool quicRestored = RestoreChromeQuicFromSnapshot();

            string appDataDir = GetAppDataFlowGateDir();
            try
            {
                if (delData == DialogResult.Yes)
                {
                    if (Directory.Exists(appDataDir)) Directory.Delete(appDataDir, true);
                }
                else
                {
                    foreach (string subDir in new[] { "bin", "runtime", "cache" })
                    {
                        string p = Path.Combine(appDataDir, subDir);
                        if (Directory.Exists(p)) Directory.Delete(p, true);
                    }
                }
            }
            catch { }

            try
            {
                string desktopLnk = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.DesktopDirectory), "FlowGate.lnk");
                if (File.Exists(desktopLnk)) File.Delete(desktopLnk);

                string startMenuDir = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.Programs), "FlowGate");
                if (Directory.Exists(startMenuDir)) Directory.Delete(startMenuDir, true);

                Registry.CurrentUser.DeleteSubKeyTree(@"Software\Microsoft\Windows\CurrentVersion\Uninstall\FlowGate", false);
            }
            catch { }

            try
            {
                string targetExe = Path.Combine(installDir, "FlowGate.exe");
                if (File.Exists(targetExe)) File.Delete(targetExe);
            }
            catch { }

            string proxyMsg = proxyRestored
                ? "已按快照恢复启用 FlowGate 前的系统代理设置。"
                : "当前系统代理未被 FlowGate 占用，保持原状未作改动。";
            string quicMsg = quicRestored
                ? "\n已按快照还原 Chrome QUIC 策略。"
                : "";
            string dataMsg = (delData == DialogResult.Yes)
                ? "所有本地配置、订阅与内核缓存均已删除。"
                : "已清理释放的内核与运行缓存；订阅与规则保留于 " + appDataDir + "。";

            MessageBox.Show("FlowGate 已完成卸载。\n\n" + proxyMsg + quicMsg + "\n" + dataMsg, "卸载完成", MessageBoxButtons.OK, MessageBoxIcon.Information);

            try
            {
                ProcessStartInfo psi = new ProcessStartInfo("cmd.exe",
                    "/C ping 127.0.0.1 -n 2 > nul & del /F /Q \"" + exePath + "\" & rmdir \"" + installDir + "\"")
                {
                    WindowStyle = ProcessWindowStyle.Hidden,
                    CreateNoWindow = true
                };
                Process.Start(psi);
            }
            catch { }
        }
    }

    public class SetupForm : Form
    {
        private TextBox txtDir;
        private CheckBox chkDesktop;
        private CheckBox chkStartMenu;
        private CheckBox chkLaunch;
        private Button btnInstall;
        private Button btnBrowse;
        private Label lblStatus;
        private ProgressBar bar;

        public SetupForm()
        {
            bool dark = Program.IsWindowsDarkMode();
            Color bgForm = dark ? Color.FromArgb(16, 23, 38) : Color.FromArgb(242, 245, 249);
            Color bgHeader = dark ? Color.FromArgb(24, 34, 54) : Color.White;
            Color inkMain = dark ? Color.FromArgb(241, 245, 249) : Color.FromArgb(15, 23, 42);
            Color inkMuted = dark ? Color.FromArgb(148, 163, 184) : Color.FromArgb(71, 85, 105);
            Color bgInput = dark ? Color.FromArgb(24, 34, 54) : Color.White;

            this.Text = "FlowGate v" + Program.AppVersion + " 安装向导";
            this.ClientSize = new Size(520, 355);
            this.FormBorderStyle = FormBorderStyle.FixedDialog;
            this.MaximizeBox = false;
            this.StartPosition = FormStartPosition.CenterScreen;
            this.BackColor = bgForm;
            this.ForeColor = inkMain;
            this.Font = new Font("Microsoft YaHei UI", 9.5f, FontStyle.Regular);
            try { this.Icon = Icon.ExtractAssociatedIcon(Assembly.GetExecutingAssembly().Location); } catch { }

            Panel header = new Panel
            {
                Dock = DockStyle.Top,
                Height = 84,
                BackColor = bgHeader
            };

            Label title = new Label
            {
                Text = "安装 FlowGate v" + Program.AppVersion + " (Windows x64)",
                Font = new Font("Microsoft YaHei UI", 13.5f, FontStyle.Bold),
                ForeColor = inkMain,
                Location = new Point(24, 18),
                AutoSize = true
            };

            Label sub = new Label
            {
                Text = "内置 Mihomo 订阅内核 · 按应用与域名分流 · 支持驻留系统托盘",
                ForeColor = inkMuted,
                Location = new Point(25, 50),
                AutoSize = true
            };
            header.Controls.Add(title);
            header.Controls.Add(sub);
            this.Controls.Add(header);

            Label lblPath = new Label
            {
                Text = "目标安装目录：",
                ForeColor = inkMain,
                Location = new Point(24, 104),
                AutoSize = true
            };
            this.Controls.Add(lblPath);

            string defaultDir = Path.Combine(
                Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                "Programs",
                "FlowGate"
            );
            // Prefer the previous install location so upgrades land in place.
            try
            {
                using (RegistryKey k = Registry.CurrentUser.OpenSubKey(@"Software\Microsoft\Windows\CurrentVersion\Uninstall\FlowGate", false))
                {
                    string prev = k != null ? k.GetValue("InstallLocation") as string : null;
                    if (!string.IsNullOrEmpty(prev) && Directory.Exists(prev))
                        defaultDir = prev;
                }
            }
            catch { }

            txtDir = new TextBox
            {
                Text = defaultDir,
                BackColor = bgInput,
                ForeColor = inkMain,
                Location = new Point(24, 128),
                Size = new Size(382, 28)
            };
            this.Controls.Add(txtDir);

            btnBrowse = new Button
            {
                Text = "浏览...",
                Location = new Point(414, 126),
                Size = new Size(82, 30),
                BackColor = bgHeader,
                ForeColor = inkMain,
                FlatStyle = FlatStyle.Flat
            };
            btnBrowse.Click += OnBrowse;
            this.Controls.Add(btnBrowse);

            chkDesktop = new CheckBox
            {
                Text = "创建桌面快捷方式",
                Checked = true,
                ForeColor = inkMain,
                Location = new Point(26, 172),
                AutoSize = true
            };
            this.Controls.Add(chkDesktop);

            chkStartMenu = new CheckBox
            {
                Text = "添加到 Windows 开始菜单",
                Checked = true,
                ForeColor = inkMain,
                Location = new Point(26, 200),
                AutoSize = true
            };
            this.Controls.Add(chkStartMenu);

            chkLaunch = new CheckBox
            {
                Text = "安装完成后立即启动 FlowGate",
                Checked = true,
                ForeColor = inkMain,
                Location = new Point(26, 228),
                AutoSize = true
            };
            this.Controls.Add(chkLaunch);

            bar = new ProgressBar
            {
                Location = new Point(24, 266),
                Size = new Size(472, 14),
                Visible = false
            };
            this.Controls.Add(bar);

            lblStatus = new Label
            {
                Text = "仅支持 Windows 10/11 (x64)，导入订阅链接即可独立运行。",
                ForeColor = inkMuted,
                Location = new Point(24, 266),
                AutoSize = true
            };
            this.Controls.Add(lblStatus);

            btnInstall = new Button
            {
                Text = "立即安装",
                Location = new Point(386, 304),
                Size = new Size(110, 34),
                BackColor = Color.FromArgb(29, 78, 216),
                ForeColor = Color.White,
                FlatStyle = FlatStyle.Flat
            };
            btnInstall.FlatAppearance.BorderSize = 0;
            btnInstall.Click += OnInstall;
            this.Controls.Add(btnInstall);

            Button btnCancel = new Button
            {
                Text = "取消",
                Location = new Point(290, 304),
                Size = new Size(86, 34),
                BackColor = bgHeader,
                ForeColor = inkMain,
                FlatStyle = FlatStyle.Flat
            };
            btnCancel.Click += (s, e) => this.Close();
            this.Controls.Add(btnCancel);
        }

        private void OnBrowse(object sender, EventArgs e)
        {
            using (FolderBrowserDialog fbd = new FolderBrowserDialog())
            {
                fbd.SelectedPath = txtDir.Text;
                fbd.Description = "选择 FlowGate 安装位置";
                if (fbd.ShowDialog() == DialogResult.OK)
                {
                    txtDir.Text = fbd.SelectedPath;
                }
            }
        }

        private void OnInstall(object sender, EventArgs e)
        {
            string targetDir = txtDir.Text.Trim();
            if (string.IsNullOrEmpty(targetDir)) return;

            btnInstall.Enabled = false;
            btnBrowse.Enabled = false;
            lblStatus.Visible = false;
            bar.Visible = true;
            bar.Value = 15;
            Application.DoEvents();

            try
            {
                Program.StopOwnedProcesses(targetDir);
                Directory.CreateDirectory(targetDir);

                string pFlag = Path.Combine(targetDir, "portable.flag");
                if (File.Exists(pFlag)) File.Delete(pFlag);

                bar.Value = 40;
                Application.DoEvents();

                string targetExe = Path.Combine(targetDir, "FlowGate.exe");
                Assembly asm = Assembly.GetExecutingAssembly();
                using (Stream res = asm.GetManifestResourceStream("FlowGate.exe.gz"))
                {
                    if (res == null) throw new Exception("安装包内未找到程序载荷资源");
                    using (GZipStream gz = new GZipStream(res, CompressionMode.Decompress))
                    using (FileStream fs = new FileStream(targetExe, FileMode.Create, FileAccess.Write))
                    {
                        gz.CopyTo(fs);
                    }
                }

                bar.Value = 75;
                Application.DoEvents();

                string uninstallExe = Path.Combine(targetDir, "Uninstall.exe");
                string selfPath = asm.Location;
                if (!string.Equals(Path.GetFullPath(selfPath), Path.GetFullPath(uninstallExe), StringComparison.OrdinalIgnoreCase))
                {
                    File.Copy(selfPath, uninstallExe, true);
                }

                RegisterUninstaller(targetDir, targetExe, uninstallExe);

                if (chkDesktop.Checked)
                {
                    string deskLnk = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.DesktopDirectory), "FlowGate.lnk");
                    CreateShortcut(deskLnk, targetExe, targetDir, "FlowGate Windows 应用分流客户端");
                }
                if (chkStartMenu.Checked)
                {
                    string smDir = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.Programs), "FlowGate");
                    Directory.CreateDirectory(smDir);
                    CreateShortcut(Path.Combine(smDir, "FlowGate.lnk"), targetExe, targetDir, "FlowGate Windows 应用分流客户端");
                    CreateShortcut(Path.Combine(smDir, "卸载 FlowGate.lnk"), uninstallExe, targetDir, "卸载 FlowGate", "--uninstall");
                }

                bar.Value = 100;
                Application.DoEvents();

                if (chkLaunch.Checked)
                {
                    Process.Start(new ProcessStartInfo(targetExe) { WorkingDirectory = targetDir });
                }
                else
                {
                    MessageBox.Show("FlowGate v" + Program.AppVersion + " 安装完成。", "安装成功", MessageBoxButtons.OK, MessageBoxIcon.Information);
                }
                this.Close();
            }
            catch (Exception ex)
            {
                bar.Visible = false;
                lblStatus.Visible = true;
                btnInstall.Enabled = true;
                btnBrowse.Enabled = true;
                MessageBox.Show("安装失败：" + ex.Message, "错误", MessageBoxButtons.OK, MessageBoxIcon.Error);
            }
        }

        private static void RegisterUninstaller(string installDir, string mainExe, string uninstallExe)
        {
            using (RegistryKey k = Registry.CurrentUser.CreateSubKey(@"Software\Microsoft\Windows\CurrentVersion\Uninstall\FlowGate"))
            {
                if (k == null) return;
                k.SetValue("DisplayName", "FlowGate 应用分流客户端");
                k.SetValue("DisplayIcon", mainExe);
                k.SetValue("DisplayVersion", Program.AppVersion);
                k.SetValue("Publisher", "AshJuly");
                k.SetValue("InstallLocation", installDir);
                k.SetValue("UninstallString", "\"" + uninstallExe + "\" --uninstall");
                k.SetValue("NoModify", 1, RegistryValueKind.DWord);
                k.SetValue("NoRepair", 1, RegistryValueKind.DWord);
            }
        }

        private static void CreateShortcut(string lnkPath, string targetPath, string workDir, string desc, string args = "")
        {
            Type t = Type.GetTypeFromProgID("WScript.Shell");
            if (t == null) return;
            dynamic shell = Activator.CreateInstance(t);
            dynamic sc = shell.CreateShortcut(lnkPath);
            sc.TargetPath = targetPath;
            sc.WorkingDirectory = workDir;
            sc.Description = desc;
            if (!string.IsNullOrEmpty(args)) sc.Arguments = args;
            sc.Save();
        }
    }
}
