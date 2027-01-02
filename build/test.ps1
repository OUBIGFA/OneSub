param([string]$GoRoot = $env:GOROOT, [string[]]$Packages = @('./...'), [switch]$GoOnly, [string]$PackageRoot, [string]$TestName, [switch]$NativeDesktop, [switch]$CoreOnly, [switch]$WorkersOnly)
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
if (([int]$CoreOnly.IsPresent + [int]$NativeDesktop.IsPresent + [int]$WorkersOnly.IsPresent) -gt 1) { throw 'CoreOnly, WorkersOnly and NativeDesktop are separate test scopes' }
if ($WorkersOnly) {
    # Font/ASS and subtitle format regressions are ordinary child processes.
    # They need their built runtimes, but never a desktop or an installed app.
    $env:PYTHONUTF8 = '1'
    $env:ONESUB_SUBTITLE_WORKER = Join-Path $root 'build/output/subtitle-core/OneSub.SubtitleCore.exe'
    $env:ONESUB_FFMPEG = Join-Path $root 'build/output/media-tools/ffmpeg.exe'
    if ($PackageRoot) {
        $runtimeRoot = [IO.Path]::GetFullPath($PackageRoot)
        $env:ONESUB_SUBTITLE_WORKER = Join-Path $runtimeRoot 'subtitle-core/OneSub.SubtitleCore.exe'
        $env:ONESUB_FFMPEG = Join-Path $runtimeRoot 'media-tools/ffmpeg.exe'
    }
    if (-not (Test-Path -LiteralPath $env:ONESUB_SUBTITLE_WORKER)) { throw 'Run build/build-subtitle.ps1 first' }
    if (-not (Test-Path -LiteralPath $env:ONESUB_FFMPEG)) { throw 'Prepare the media runtime first' }
    Push-Location $root
    try {
        & python -m unittest discover -s tests/regression -v
        if ($LASTEXITCODE -ne 0) { throw 'Subtitle worker regression failed' }
    } finally { Pop-Location }
    return
}
if ($CoreOnly) {
    # Business-package unit tests need no window, private desktop or model.
    if (-not $GoRoot) { $GoRoot = Join-Path $root '.local/toolchains/go1.27.4/go' }
    $env:GOROOT = $GoRoot
    $env:GOTOOLCHAIN = 'local'
    $env:PATH = "$GoRoot/bin;$env:PATH"
    $env:GOMODCACHE = Join-Path $root '.local/gomodcache'
    $env:GOCACHE = Join-Path $root '.local/gocache'
    $env:PYTHONUTF8 = '1'
    $env:ONESUB_SUBTITLE_WORKER = Join-Path $root 'build/output/subtitle-core/OneSub.SubtitleCore.exe'
    $env:ONESUB_SKILL_ROOT = Join-Path $root 'third_party/skills/srt-subtitle-translator'
    $env:ONESUB_FFMPEG = Join-Path $root 'build/output/media-tools/ffmpeg.exe'
    $env:ONESUB_FFPROBE = Join-Path $root 'build/output/media-tools/ffprobe.exe'
    $patchedMod = & python (Join-Path $root 'tools/prepare_mygo.py')
    if ($LASTEXITCODE -ne 0) { throw 'MyGo patch preparation failed' }
    $env:GOFLAGS = "`"-modfile=$patchedMod`" -tags=mygo_nowebview"
    $defaultCorePackages = -not $PSBoundParameters.ContainsKey('Packages')
    if ($defaultCorePackages) { $Packages = @('./internal/...') }
    Push-Location (Join-Path $root 'apps/desktop')
    try {
        & go run github.com/egoist/mygo/cmd/mygo generate
        if ($LASTEXITCODE -ne 0) { throw 'Message catalog generation failed' }
        $arguments = @('-tags=mygo_nowebview', '-timeout=10m')
        if ($TestName) { $arguments += @('-run', $TestName) }
        & go test @Packages @arguments
        if ($LASTEXITCODE -ne 0) { throw 'Core unit tests failed' }
        if ($defaultCorePackages -and -not $TestName) {
            # Exact names avoid accidentally opting in a future native view
            # test with a similar prefix. The design checks use software rendering only.
            $applicationTests = @(
                'SoundboxWorkspace', 'SoundboxStatusLayout', 'SoundboxTimeline', 'SoundboxRequest', 'SoundboxDubbing', 'SoundboxMidi',
                'BusinessPackagesDoNotImportViews', 'VideoEncodingChoices',
                'SpeechRegionsKeepPartiallyConfirmedDialogue', 'SpeechRegionsConfirmUnpaddedCandidatesBeforeJoining', 'SpeechRegionsRecoverClippedSpeech',
                'NativePlayerBuildExcludesWebView', 'NativePlayerControlsAndSubtitleSeek', 'NativePlayerRendersOpaqueVideoAndSubtitleLayer',
                'VideoPlaybackDrivesSubtitleList', 'VideoPlaybackWithoutListFollow', 'VideoPlaybackKeepsControlsUsable', 'SingleClickStartsContinuousVideoFollow',
                'PlaybackKeepsManualScrollUntilLocate', 'ManualScrollHoldOnBothSubtitleTracks', 'SourceMonitorFollowsWorkbenchVideo',
                'PlayerCodecDetection', 'PlayerCodecRecovery', 'PlayerCodecWorkbench',
                'NativePlayerOpensAndSeeksH264File', 'NativePlayerUsesDisplayAspect', 'PlayerKeepsNativeViewport',
                'PlayerViewportSurvivesTasksAndResizing', 'SubtitlePlaybackActionsAndBoundaries',
                'PlaybackSpeed', 'LoopPlayback', 'VolumeAndMuteAreRemembered',
                'PlayerCueButtonsFollowVisibleTrackAndKeepPlaybackState', 'FullscreenPreviewRestoresWorkbench',
                'PlayerTransportGroupsFitNarrowPanes', 'TaskProgressBlocksSubtitlePlayback',
                'TaskProgressPreservesPlayingVideo', 'TaskDiscardsPendingSubtitlePlayback',
                'TaskDisablesPlayerContextActionsAndRestoresThem',
                'StyleChangesRefreshWithoutWaitingForInputToStop', 'BackgroundTaskDoesNotBlockPendingPreview',
                'ShortSubtitleSelectionAndBatchDelete', 'ShortSubtitleSelectionReplacesChecksAndUsesActiveLayer',
                'BatchDeleteLastTranslationKeepsSaveAndUndo', 'ChineseConversionUsesActiveLayerSelectionAndOneUndo',
                'ChineseConversionToolbarFitsAndShowsDirections',
                'SubtitleSpacingUsesActiveLayerSelectionAndOneUndo', 'SubtitleSpacingAllAndNoOp',
                'SubtitleSpacingToolbarFits',
                'PunctuationControlsAreSharedByRecognitionAndTranslation', 'RecognitionRevisionKeepsTimingAndEvidence',
                'CorrectionPromptAutoGrowAndManualResize', 'ModelListResizesWhilePressed',
                'ClonedVoiceLibraryKeepsAVerifiedClip', 'ClonedVoiceNeedsACloningModel', 'ClonedVoiceReachesComfyTemplate',
                'WorkflowSwitchesKeepSettingsAndAlignedActions',
                'CohereNeedsOnlyNativeModelByDefault', 'CohereRouteKeepsNativeTiming', 'CohereNativeControlsPersist', 'CohereFinalPartialMillisecond', 'CohereCUDAIsOptional', 'CohereCUDAMultiLibrarySelection',
                'CohereSettingsDisclosureAndPersistence', 'RecognitionOptionsOnlyInSettings', 'DropdownSelectionsKeepDialogAndLayoutGeometry',
                'RecognitionLocalSegmentationFile', 'CohereNativeWordsSurviveSubtitleSegmentation',
                'CommandPaletteAndShortcuts', 'UndoOverConfirmation', 'ProgressiveDisclosureAndContextAware', 'EdgeStatesAndZeroMatch',
                'TranslationReviewFitsViewportWithoutStretching',
                'SubtitleNavigationCapsuleSeparatesSelectedRow',
                'SubtitleSelectionReachesRightEdge', 'TranslationSelectionKeepsEveryColumnReadable',
                'RetranslationSelectionKeepsSecondaryTextReadable',
                'DesignAlignment', 'InterfaceTextContrast', 'ViewsDoNotLayOutFromEarlierFrames', 'SizeExportForm', 'SizeExportEntryAndTextScaling',
                'EditableTimecodeDoubleClickBlurNeverDriftsTime', 'TimelineTrackResizeAndStyleCardCenterAlignment',
                'MonitorAndTimelineTimecodesStayIdentical', 'StudioPlaybackPointerInput', 'TimelineRulerCommands', 'StyleColorSelection',
                'DialogPressSurvivesRefresh', 'WorkspacePickersSurviveRefresh', 'WorkspaceEditsSurviveSwitching', 'WorkflowAutosavesAfterConsecutiveEdits', 'TeleprompterReadingShortcuts', 'SubtitleEscapeClearsSelectionBeforeSearch',
                'UnifiedComposePipelineExportsEditAndDeliverBySpecAndSize',
                'ElapsedTimeUsesReadableUnits', 'TaskTimingExcludesPausedAndFinishedWait',
                'FinishTaskFreezesPreviousModuleBeforeStartingNext',
                'TaskFailuresKeepReasonInStatusBar', 'SuccessfulRetryClearsOnlyItsError', 'WorkspaceTabsAndWindowTitle',
                'QueueErrorRecovery', 'QueueErrorsStayWithTheirOperation', 'WorkbenchErrorRecovery',
                'ValidationErrorRechecksAfterCorrections', 'CorrectingSubtitleClearsComposeAndSaveErrors',
                'TaskErrorClearsWhenTheNextTaskStarts', 'TranslationRetryNoteClearsOnProgress',
                'FileQueueProgressKeepsTabHover', 'StationaryHoverSurvivesRefresh', 'StatusBarHoverShowsFullTruncatedMessage',
                'ModuleTimesFitBothLanguagesAtEveryScale', 'FooterKeepsMessagesAndTimesOnOneLineWhenTheyFit',
                'TranslationJournalRestoresCompletedAndDraftTextWithoutKeys',
                'SubtitleIssueFilterUsesInterruptedLiveRows', 'SenseGroupStreamingAndPlainProgressStates', 'SenseGroupPreTableProgressStates',
                'CompositionRespectsOptimizedEdits', 'CompositionFirstTranslationSurvivesFilter', 'CompositionChecksOnlySelectedFields', 'CompositionLocatesRemainingOptimizedIssues',
                'CompositionRefusesSeriousSubtitlesWithTheirNumbers', 'CompositionRejectsDirectStartBeforeOpeningOutputPicker',
                'CompositionAcceptsOriginalSplitAndMergeAfterTranslation', 'CompositionKeepsAdvisoryWarningsNonblocking',
                'CompositionDialogKeepsGeometryWhenContentRevealsIssues', 'CompositionDetectsGlyphsFromFreshStyleReport',
                'CompactWorkbenchKeepsSubtitlesReadable', 'UpdatedPaneOrderAndRatio', 'StudioTimelineZoom',
                'StudioPlayheadCenter', 'StudioBinDragToTimeline',
                'StudioMonitorGuidesAndIcons', 'StudioMonitorVolume', 'StudioProxyPreviewAndOriginalExport',
                'StudioSplitPlaybackKeepsSource', 'StudioClearStopsPreviewWork', 'StudioNumericSpeedAndLockedPlacement',
                'StudioSyntheticClipsSurviveView', 'StudioDisjointRippleSelection', 'StudioCompoundTimingAndBreakApart',
                'StudioInspectorWritesClipSettings', 'StudioPasteKeepsAlignmentAndTitle', 'StudioBinCompoundSources',
                'StudioClipEdgeEdits', 'StudioFreezeLastFrame', 'StudioReplaceMediaSingleUndo',
                'StudioLinkControls', 'StudioDetachAndRelink', 'StudioTrackToolsAfterAddingLanes', 'StudioTimelineTools', 'StudioRippleHistory', 'StudioTimelineBoxSelection',
                'StudioExportLayerEffects', 'ClipFrameMatching', 'EditedSubtitleTiming', 'ProjectKeepsTheStudioGraph',
                'DynamicTracksSoloLinkageDetachAndBlendMask', 'TimelineScrubAndDeselect', 'EditWorkspaceActionsAndShortcuts',
                'EditEffectsMathAndComposite', 'SequenceAdvancedFeaturesExportAndPreview', 'StudioTabsFillWidthAndShareSingleBaseline',
                'StudioMonitorTabsCentered', 'TimelineHoverSpaceSwitchesToTimelineAndPlays', 'EditWorkspaceImportMediaWithoutStore', 'MediaBinViewsZoomRenameFilterAndPlacement',
                'MediaBinLargeSmallDifferenceAndSmoothZoom', 'CapCutSpeedSliderRangeAndAtempo', 'ParseSeekInput',
                'StorageRedirectedRoot', 'StorageRejectsEscapingAndLinkedParentPaths', 'StorageRefusesChangedDirectoryLinks',
                'StudioPanelResize', 'StudioMediaDrag', 'StudioPackedTrackDrag', 'StudioComfySettings', 'StudioRippleAndJoin', 'VoiceTuning',
                'StudioProgramFollowsEdits', 'StudioSplitMonitorSyncsAndResizes', 'PreviewFrame', 'StudioPreviewsSeekAndCache', 'ProgramPicture', 'ProgramPictureAcrossCuts', 'ProgramSound',
                'MCPServerTools', 'MCPPreflightAvoidsExpensiveWork', 'MCPTimelineReadEditAndContracts', 'StudioClipIDStability', 'StudioRender', 'StudioSequence', 'StudioSequenceProjection', 'StudioEditingGestures', 'StudioSpeechModels',
                'MCPTranslationSavesAndResumes', 'MCPFileWorkflow', 'TranslationQueueTranslatesFilesAndResumesFromCache', 'TranslationQueuePanelShowsOutcomes', 'FillerLinesHoldOnlyInterjections', 'StudioEditByTextCutsCheckedLinesInOneStep', 'OneBotToolsStageChangesAndApplyAsOneUndoStep', 'OneBotUnboundedAgentLoopAndCancelKeepsStagedChanges', 'OneBotPanelDocksBesideTheWorkspace', 'OneBotTopbarToggleRendersDistinctIconWhenOpen', 'OneBotProviderAndModelSwitchingInPanel', 'OneBotInputAutoGrowAndManualResize', 'OneBotRichFeaturesReasoningMarkdownSessionsAndGranularDiff', 'OneBotSingleIconAnchorAndLiftedComposerSurface', 'TranslationQueueContinuesWithoutRebuildingAgain', 'TranslationRunsBesideOtherWork', 'BilingualTimelineCaptionsUseBothLayerStyles', 'TitleAnimationsPlayAsEntryHoldAndExit', 'StudioCutsTimedFillerWordsAndHidesThemInText', 'StillPicturesKeepTransparencyInExportAndPreview', 'StickerPicturesAreTransparent', 'StickerLibrarySearchesEmojiAndIcons', 'QueueRemovesWaitingFilesDuringARun', 'QueueClearsFinishedFilesAndOffersToContinue', 'TimelineExportsGIF', 'CoverRendersTitleOverBackgroundAtPlatformSize', 'CoverIntroMovesTheTimelineAsOneStep', 'CoverDialogLaysOutItsControls', 'CommandLineValidatesExportsCaptionsAndRendersProjects', 'TeleprompterScrollsAndFollowsTheVoice', 'TeleprompterTakesSubtitleTextAndReads', 'BatchQueueRestoresOutcomesAfterRestart', 'BatchQueueKeepsFilesOnceAndSurvivesRestart', 'BatchRecognizeTranslatePipelinesImmediatelyAndQueuesRest', 'BatchRecognizeTranslateQueueViewShowsLinkedStatus', 'BatchRecognizeTranslateContinuesFailedTranslationInPlace',
                'PlainTranslationTrackIsNotLabeledOptimized',
                'TranslationRestartAction', 'FreshTranslationUsesCurrentModelAndSource',
                'PlainTranslationCountUsesActualTimeline', 'StatusBarCountsActualTracksAndSurvivesTasks',
                'StatusBarCountsFitBeforeOutputInBothThemes', 'UsedModuleTimesAndCountsFlankWorkspaceTabs',
                'InstallerReleaseDetectsPublishedVersionWithoutSignedArchive',
                'InstallerReleaseComparesProductVersionsNumerically',
                'InstallerReleaseDoesNotOfferUnpublishedOrUnrelatedDownloads',
                'InstallerReleaseDistinguishesAbsenceFailureAndCancellation',
                'InstallerReleaseStatusOffersManualDownloadWithoutAutomaticInstall',
                'InstallerReleaseFallbackOnlyUsesMissingFeed',
                'OrderedUpdateVersionKeepsTheProductAndComparesBuilds',
                'AutomaticCheckScheduleStopsOnActualExit',
                'ModelDownloadsShowProgressRunConcurrentlyAndSurviveClosingManager', 'ModelProgressKeepsFileList',
                'SettingsNavigationDuringProgress', 'CatalogViewport', 'ModelFileScrollDuringProgress',
                'ProviderSettingsIndependentFromModelManagement', 'ModelSettingsWorkspaces', 'ModelSettingsEntryPoints', 'ModelSettingsRevealSelection', 'ModelManagerShowsStructuredDetailsAndInlineFolder',
                'ModelSettingsMissingRecognitionFiles', 'SettingsAsrDisablesMissingModelsAndKeepsManagementCatalog',
                'LanguageRoutesWithoutDownloadsKeepManagementAvailable', 'RouteMissingModelDialogOpensModelManager',
                'NativeWorkbenchUsesDirectActionsAndSettings',
                'StemPreferencesAndEngines', 'StemControls', 'StemRejectsInvalidRequests',
                'SettingsNetworkProxyUIAndPersistence',
                'BundledStaticFontsRenderTrueSemiBoldWithoutSyntheticBold',
                'StudioOpaqueTextRendering', 'DisabledMenuUsesSingleDisabledColor', 'ExpandedToastTextRendering',
                'WorkspacesStayIndependentDuringComposeAndTasks', 'MonitorSourceAndTimelineUseSameTransportHeight',
                'NodeCanvasOpenTVFeaturesAndPreflight', 'NodeCanvasMenusLeftAlignedAndDismissOutside', 'OneBotAgentModesPlanChoiceCardQueueAndCanvasTools',
                'AudioEnhanceDuckRampAndCompoundFlatten', 'ValidateSequenceSupportsAdjustmentAndCompound',
                'AudioMeterPeakHoldLUFSAndDecay', 'AudioMeterConsumesWholeVariableAudioBuffer',
                'PrecisionRollSlipSlideReplaceAndCompound', 'UnifiedTimelineOpsAnchorsAndDryRun',
                'LiveIPCRoundTripAuthAndStaleCleanup', 'RenderQueueDedupeCancelAndProgression',
                'TimelineExchangeFCPXMLAndOTIO', 'ProxyFallbackStartupGuardAndOneBotModelSwitch',
                'InspectorNewControlsRenderInZHAndEN', 'LiveTimelineEditPushesUndoAndIsolatesOtherSequence',
                'FCPXMLAssetDurationCoversSourceInPointAndCompoundPreviewUsesLiveBounds',
                'ToggleUseProxiesStartsGenerationForVideoAssets',
                'LiveTimelineEditAndCheckpointRollbackOnFlushError',
                'AdjustmentLayerPreviewOverlapAndLUTIntensity',
                'TimelineOpsPrecisionEdgeCasesAndTitleRipple',
                'StartupRecoveryDialogRendersAndDismisses',
                'StoryboardRunReviewDialogAndShotStalePropagation',
                'WorkflowPreflightReuseAndDeliverCreativeNodes',
                'AdjustmentLayerOpacityFadePreviewExportAndInspector',
                'OneBotCanvasModeToolIsolationCompactionAndStatusCancel',
                'OneBotHistoryRestartSearchAndResume', 'OneBotFourDocksAndAssistant', 'OneBotClarificationAndCompactLayout'
            )
            & go test . -tags=mygo_nowebview -timeout=5m -run ('^Test(' + ($applicationTests -join '|') + ')$')
            if ($LASTEXITCODE -ne 0) { throw 'Application unit tests failed' }
            # The opt-in integration copies the bundled Node runtime into a
            # fresh profile. Keep it in its own test run so the render suite
            # cannot consume its four-minute preparation budget.
            if (-not $TestName -and $env:ONESUB_TEST_MIRLI -eq '1') {
                & go test . -tags=mygo_nowebview -timeout=5m -run '^TestSoundboxLive$'
                if ($LASTEXITCODE -ne 0) { throw 'Bundled Soundbox integration failed' }
            }
        }
    } finally { Pop-Location }
    return
}
if (-not $NativeDesktop) {
    $env:PYTHONUTF8 = '1'
    Push-Location $root
    try {
        & python tools/check_repo.py
        if ($LASTEXITCODE -ne 0) { throw 'Repository check failed' }
        & python -m unittest discover -s tests/repository -v
        if ($LASTEXITCODE -ne 0) { throw 'Repository tests failed' }
    } finally { Pop-Location }
    return
}
. (Join-Path $root 'tests/e2e/private_desktop.ps1')
if (-not [PrivateSmoke]::IsPrivateDesktop()) {
    $serialized = [Management.Automation.PSSerializer]::Serialize($PSBoundParameters)
    $encoded = [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($serialized))
    $script = "'" + $PSCommandPath.Replace("'", "''") + "'"
    $command = '$arguments=[Management.Automation.PSSerializer]::Deserialize([Text.Encoding]::Unicode.GetString([Convert]::FromBase64String(''' + $encoded + '''))); & ' + $script + ' @arguments'
    $log = Join-Path $root ('_temp/test-' + [Guid]::NewGuid().ToString('N') + '/test.log')
    Write-Output "Private-desktop test log: $log"
    $code = Invoke-OneSubPrivateDesktop -Command $command -Log $log -WorkingDirectory $root -TimeoutSeconds 2400
    Get-Content -LiteralPath $log -Encoding UTF8
    if ($code -ne 0) { throw "Private-desktop tests failed with exit code $code" }
    return
}
if (-not $GoRoot) { $GoRoot = Join-Path $root '.local/toolchains/go1.27.4/go' }
$env:GOROOT = $GoRoot
$env:PATH = "$GoRoot/bin;$env:PATH"
$env:GOMODCACHE = Join-Path $root '.local/gomodcache'
$env:GOCACHE = Join-Path $root '.local/gocache'
$patchedMod = & python (Join-Path $root 'tools/prepare_mygo.py')
if ($LASTEXITCODE -ne 0) { throw 'MyGo menu patch preparation failed' }
$env:GOFLAGS = "`"-modfile=$patchedMod`" -tags=mygo_nowebview"
$env:PYTHONUTF8 = '1'
$env:ONESUB_SUBTITLE_WORKER = Join-Path $root 'build/output/subtitle-core/OneSub.SubtitleCore.exe'
$env:ONESUB_SKILL_ROOT = Join-Path $root 'third_party/skills/srt-subtitle-translator'
$env:ONESUB_ASR_ROOT = Join-Path $root 'build/output/onesub'
$env:ONESUB_SHERPA_ROOT = Join-Path $root 'build/output/sherpa-onnx'
$env:ONESUB_FFMPEG = Join-Path $root 'build/output/media-tools/ffmpeg.exe'
$env:ONESUB_FFPROBE = Join-Path $root 'build/output/media-tools/ffprobe.exe'
if ($PackageRoot) {
    $PackageRoot = [IO.Path]::GetFullPath($PackageRoot)
    $env:ONESUB_SUBTITLE_WORKER = Join-Path $PackageRoot 'subtitle-core/OneSub.SubtitleCore.exe'
    $env:ONESUB_SKILL_ROOT = Join-Path $PackageRoot 'srt-subtitle-translator'
    $env:ONESUB_FFMPEG = Join-Path $PackageRoot 'media-tools/ffmpeg.exe'
    $env:ONESUB_FFPROBE = Join-Path $PackageRoot 'media-tools/ffprobe.exe'
    $env:ONESUB_ASR_ROOT = Join-Path $PackageRoot 'onesub'
    $env:ONESUB_SHERPA_ROOT = Join-Path $PackageRoot 'sherpa-onnx'
}
if (-not (Test-Path $env:ONESUB_SUBTITLE_WORKER)) { throw 'Run build/build-subtitle.ps1 first' }
Push-Location $root
try {
    Push-Location apps/desktop
    try {
        # Message accessors are generated from locales/*.json and not tracked.
        & go run github.com/egoist/mygo/cmd/mygo generate
        if ($LASTEXITCODE -ne 0) { throw 'Message catalog generation failed' }
        & go test github.com/egoist/mygo/internal/windows -run 'Test(Menu|OneSub(Popup|NativeSurface))' -count=1
        if ($LASTEXITCODE -ne 0) { throw 'MyGo native Windows tests failed' }
        & go test github.com/egoist/mygo/ui -run 'Test(OneSub|WebView|Tester|Field|Label|TextArea|GridView)' -count=1
        if ($LASTEXITCODE -ne 0) { throw 'MyGo input and scrolling tests failed' }
        # UI review can select a focused behavior/render pass through the same
        # setup and patched-framework checks as the complete test entry.
        # The complete native render/media suite can exceed Go's default ten
        # minutes on Windows. Keep one bounded full run without skipping tests.
        $testArguments = @('-count=1', '-timeout=20m')
        if ($TestName) { $testArguments += @('-run', $TestName) }
        & go test @Packages @testArguments
        if ($LASTEXITCODE -ne 0) { throw 'Go tests failed' }
    } finally { Pop-Location }
    if ($GoOnly) { return }
    & (Join-Path $PSScriptRoot 'test-updates.ps1')
    & $PSCommandPath -WorkersOnly -PackageRoot $PackageRoot
    & python tools/check_repo.py
    if ($LASTEXITCODE -ne 0) { throw 'Repository check failed' }
    & python -m unittest discover -s tests/repository -v
    if ($LASTEXITCODE -ne 0) { throw 'Repository tests failed' }
} finally { Pop-Location }
