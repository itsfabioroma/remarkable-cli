/* A runtime-only quick-settings row for the admitted xochitl build.
 * The original QML stays in Qt resources; only our small insertion is stored
 * here. All object creation and signal handling use public Qt APIs. */
#include <QAction>
#include <QByteArray>
#include <QCryptographicHash>
#include <QDir>
#include <QFile>
#include <QQmlComponent>
#include <QQmlContext>
#include <QQmlEngine>
#include <QSaveFile>
#include <QSignalBlocker>
#include <QThread>
#include <QUrl>

#include <cstdint>
#include <cstdio>
#include <dlfcn.h>
#include <unistd.h>

extern "C" int darkmode_ui_admitted(uintptr_t caller);
extern "C" int darkmode_is_dark(void);
extern "C" int darkmode_set_dark(int enabled);
extern "C" int darkmode_can_toggle(void);

namespace {
using ComponentCtor = void (*)(QQmlComponent *, QQmlEngine *, const QString &, QObject *);
constexpr char ctorSymbol[] = "_ZN13QQmlComponentC1EP10QQmlEngineRK7QStringP7QObject";
constexpr char sourceHash[] = "90b9b395ce9ba58ab01d13cb2a0ace9f382ba660be2c8be52f4a46ce5f56e611";

const char bottomAnchor[] =
    "                Item {\n"
    "                    Layout.preferredHeight: ArkTokens.Style.variable.platform.padding.xlarge\n"
    "                }";

const char darkModeRow[] = R"qml(                ArkControls.FoldoutToggle {
                    objectName: "remarkableDarkModeToggle"
                    Layout.fillWidth: true
                    Layout.topMargin: ArkTokens.Style.variable.platform.spacing.large
                    Layout.leftMargin: ArkTokens.Style.variable.platform.padding.xlarge
                    Layout.rightMargin: ArkTokens.Style.variable.platform.padding.xlarge
                    label: qsTr("Dark mode")
                    checked: remarkableDarkModeAction.checked
                    enabled: remarkableDarkModeAction.enabled
                    onClicked: remarkableDarkModeAction.toggle()
                }

)qml";

QString resourcePath() {
    return QStringLiteral("/qt/qml/xofm/modules/settings/qml/QuickSettingsWindow.qml");
}

bool isQuickSettings(const QString &fileName) {
    if (fileName.startsWith(QStringLiteral(":/")))
        return QDir::cleanPath(fileName.mid(1)) == resourcePath();
    const QUrl url(fileName);
    return url.isValid() && url.scheme() == QStringLiteral("qrc") &&
           url.authority().isEmpty() && !url.hasQuery() && !url.hasFragment() &&
           url.adjusted(QUrl::NormalizePathSegments).path() == resourcePath();
}

bool prepareMenu(QString *runtimePath) {
    QFile source(QStringLiteral(":") + resourcePath());
    if (!source.open(QIODevice::ReadOnly)) {
        std::fprintf(stderr, "remarkable darkmode: menu resource unavailable\n");
        return false;
    }
    QByteArray contents = source.readAll();
    if (source.error() != QFileDevice::NoError ||
        QCryptographicHash::hash(contents, QCryptographicHash::Sha256).toHex() != sourceHash) {
        std::fprintf(stderr, "remarkable darkmode: menu source mismatch; using stock menu\n");
        return false;
    }
    const QByteArray anchor(bottomAnchor);
    const qsizetype position = contents.indexOf(anchor);
    if (position < 0 || contents.indexOf(anchor, position + anchor.size()) >= 0) {
        std::fprintf(stderr, "remarkable darkmode: menu insertion point mismatch\n");
        return false;
    }
    contents.insert(position, darkModeRow);
    *runtimePath = QStringLiteral("/run/remarkable-cli-darkmode/QuickSettingsWindow.qml");
    QSaveFile output(*runtimePath);
    output.setDirectWriteFallback(false);
    if (!output.open(QIODevice::WriteOnly) ||
        !output.setPermissions(QFileDevice::ReadOwner | QFileDevice::WriteOwner) ||
        output.write(contents) != contents.size() || !output.commit()) {
        std::fprintf(stderr, "remarkable darkmode: runtime menu write failed\n");
        return false;
    }
    return true;
}

bool exposeAction(QQmlEngine *engine) {
    const QString name = QStringLiteral("remarkable-cli-darkmode-action");
    QObject *existing = engine->findChild<QObject *>(name, Qt::FindDirectChildrenOnly);
    QAction *action = qobject_cast<QAction *>(existing);
    if (existing && !action) {
        std::fprintf(stderr, "remarkable darkmode: menu action name conflict\n");
        return false;
    }
    if (!action) {
        action = new QAction(engine);
        action->setObjectName(name);
        action->setCheckable(true);
        QObject::connect(action, &QAction::toggled, action, [action](bool checked) {
            if (!darkmode_set_dark(checked ? 1 : 0))
                std::fprintf(stderr, "remarkable darkmode: mode switch unavailable\n");
            {
                /* Restore the actual state without recursively invoking this slot. */
                const QSignalBlocker blocker(action);
                action->setChecked(darkmode_is_dark() != 0);
            }
            action->setEnabled(darkmode_can_toggle() != 0);
        });
    }
    {
        const QSignalBlocker blocker(action);
        action->setChecked(darkmode_is_dark() != 0);
    }
    action->setEnabled(darkmode_can_toggle() != 0);
    engine->rootContext()->setContextProperty(
        QStringLiteral("remarkableDarkModeAction"), action);
    return true;
}
} // namespace

extern "C" __attribute__((visibility("default")))
void darkmode_qml_component_ctor(QQmlComponent *, QQmlEngine *, const QString &, QObject *)
    __asm__("_ZN13QQmlComponentC1EP10QQmlEngineRK7QStringP7QObject");

extern "C" void darkmode_qml_component_ctor(QQmlComponent *component, QQmlEngine *engine,
                                           const QString &fileName, QObject *parent) {
    const uintptr_t caller =
        reinterpret_cast<uintptr_t>(__builtin_extract_return_addr(__builtin_return_address(0)));
    static const ComponentCtor realCtor =
        reinterpret_cast<ComponentCtor>(dlsym(RTLD_NEXT, ctorSymbol));
    if (!realCtor) {
        std::fprintf(stderr, "remarkable darkmode: Qt component constructor unavailable\n");
        _exit(127);
    }
    if (!darkmode_ui_admitted(caller) || !engine || !isQuickSettings(fileName) ||
        QThread::currentThread() != engine->thread()) {
        realCtor(component, engine, fileName, parent);
        return;
    }
    QString runtimePath;
    if (!prepareMenu(&runtimePath) || !exposeAction(engine)) {
        realCtor(component, engine, fileName, parent);
        return;
    }
    realCtor(component, engine, runtimePath, parent);
    if (!component->isReady()) {
        const QByteArray error = component->errorString().toUtf8();
        std::fprintf(stderr, "remarkable darkmode: custom menu unavailable; using stock menu: %.384s\n",
                     error.constData());
        component->~QQmlComponent();
        realCtor(component, engine, fileName, parent);
    }
}
